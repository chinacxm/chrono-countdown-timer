package main

import (
	"embed"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

//go:embed index.html manifest.json
var embeddedFiles embed.FS

const ntpEpochDelta = 2208988800.0

type ntpServerSpec struct {
	ID    string
	Host  string
	Label string
}

var ntpServers = []ntpServerSpec{
	{ID: "aliyun", Host: "ntp.aliyun.com", Label: "阿里云 NTP"},
	{ID: "tencent", Host: "ntp.tencent.com", Label: "腾讯云 NTP"},
	{ID: "pool", Host: "cn.pool.ntp.org", Label: "中国 NTP Pool"},
	{ID: "windows", Host: "time.windows.com", Label: "Windows NTP"},
}

type ntpResult struct {
	Host          string   `json:"host"`
	Label         string   `json:"label"`
	Source        string   `json:"source"`
	OffsetMs      float64  `json:"offset_ms"`
	RTTMs         float64  `json:"rtt_ms"`
	ServerEpochMs float64  `json:"server_epoch_ms"`
	LocalEpochMs  float64  `json:"local_epoch_ms"`
	ServerNowMs   float64  `json:"server_now_ms"`
	ProcessingMs  float64  `json:"processing_ms"`
	Errors        []string `json:"errors,omitempty"`
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func ntpTimestampToUnixSec(sec, frac uint32) float64 {
	return (float64(sec) - ntpEpochDelta) + (float64(frac) / 4294967296.0)
}

func querySNTP(host string, timeout time.Duration) (ntpResult, error) {
	conn, err := net.DialTimeout("udp", net.JoinHostPort(host, "123"), timeout)
	if err != nil {
		return ntpResult{}, err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(timeout))

	req := make([]byte, 48)
	req[0] = 0x23 // LI=0, VN=4, Mode=3 (client)

	t1Wall := float64(time.Now().UnixNano()) / 1e9
	t1Mono := time.Now()

	if _, err := conn.Write(req); err != nil {
		return ntpResult{}, err
	}

	resp := make([]byte, 48)
	n, err := conn.Read(resp)
	if err != nil {
		return ntpResult{}, err
	}
	if n < 48 {
		return ntpResult{}, fmt.Errorf("short NTP response: %d bytes", n)
	}

	rttSec := time.Since(t1Mono).Seconds()
	t4Wall := t1Wall + rttSec

	recvSec := binary.BigEndian.Uint32(resp[32:36])
	recvFrac := binary.BigEndian.Uint32(resp[36:40])
	txSec := binary.BigEndian.Uint32(resp[40:44])
	txFrac := binary.BigEndian.Uint32(resp[44:48])

	t2 := ntpTimestampToUnixSec(recvSec, recvFrac)
	t3 := ntpTimestampToUnixSec(txSec, txFrac)

	offsetSec := ((t2 - t1Wall) + (t3 - t4Wall)) / 2.0
	serverAtT4 := t4Wall + offsetSec

	return ntpResult{
		Host:          host,
		Source:        "sntp",
		OffsetMs:      round2(offsetSec * 1000.0),
		RTTMs:         round2(rttSec * 1000.0),
		ServerEpochMs: round2(serverAtT4 * 1000.0),
		LocalEpochMs:  round2(t4Wall * 1000.0),
	}, nil
}

func querySingleHTTP(targetURL, label string) (ntpResult, error) {
	client := &http.Client{Timeout: 2500 * time.Millisecond}
	t0Mono := time.Now()
	t0Wall := float64(time.Now().UnixNano()) / 1e9
	method := http.MethodHead
	if strings.Contains(targetURL, "suning.com") {
		method = http.MethodGet
	}
	req, err := http.NewRequest(method, targetURL, nil)
	if err != nil {
		return ntpResult{}, err
	}
	req.Header.Set("User-Agent", "CHRONO-TimeSync/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return ntpResult{}, err
	}
	rttSec := time.Since(t0Mono).Seconds()
	t4Wall := t0Wall + rttSec

	var serverSec float64
	var ok bool
	if strings.Contains(targetURL, "suning.com") {
		var payload struct {
			SysTime2 string `json:"sysTime2"`
		}
		if decErr := json.NewDecoder(resp.Body).Decode(&payload); decErr == nil && payload.SysTime2 != "" {
			loc := time.FixedZone("CST", 8*3600)
			if parsed, parseErr := time.ParseInLocation("2006-01-02 15:04:05", payload.SysTime2, loc); parseErr == nil {
				serverSec = float64(parsed.UnixNano())/1e9 + 0.5
				ok = true
			}
		}
	}
	if !ok {
		if dateHdr := resp.Header.Get("Date"); dateHdr != "" {
			if parsed, parseErr := http.ParseTime(dateHdr); parseErr == nil {
				serverSec = float64(parsed.UnixNano())/1e9 + 0.5
				ok = true
			}
		}
	}
	_ = resp.Body.Close()

	if !ok {
		return ntpResult{}, fmt.Errorf("no valid Date header from %s", targetURL)
	}
	estServerAtT4 := serverSec + rttSec/2.0
	offsetSec := estServerAtT4 - t4Wall
	return ntpResult{
		Host:          targetURL,
		Label:         label,
		Source:        "http",
		OffsetMs:      round2(offsetSec * 1000.0),
		RTTMs:         round2(rttSec * 1000.0),
		ServerEpochMs: round2(estServerAtT4 * 1000.0),
		LocalEpochMs:  round2(t4Wall * 1000.0),
	}, nil
}

func queryHTTPTime() (ntpResult, error) {
	urls := []struct {
		url   string
		label string
	}{
		{"https://quan.suning.com/getSysTime.do", "HTTP (苏宁授时)"},
		{"https://www.baidu.com", "HTTP Date (百度)"},
		{"https://www.aliyun.com", "HTTP Date (阿里云)"},
	}

	var lastErr error
	for _, u := range urls {
		res, err := querySingleHTTP(u.url, u.label)
		if err == nil {
			return res, nil
		}
		lastErr = err
	}
	return ntpResult{}, fmt.Errorf("all HTTP time sources failed: %v", lastErr)
}

func queryBySource(source, customTarget string) ntpResult {
	source = strings.ToLower(strings.TrimSpace(source))
	customTarget = strings.TrimSpace(customTarget)

	if source == "custom" && customTarget != "" {
		if strings.HasPrefix(strings.ToLower(customTarget), "http://") || strings.HasPrefix(strings.ToLower(customTarget), "https://") {
			if res, err := querySingleHTTP(customTarget, "自定义 HTTP"); err == nil {
				return res
			}
		} else {
			var best *ntpResult
			for i := 0; i < 2; i++ {
				res, err := querySNTP(customTarget, 2000*time.Millisecond)
				if err != nil {
					break
				}
				if best == nil || res.RTTMs < best.RTTMs {
					copyRes := res
					best = &copyRes
				}
			}
			if best != nil {
				best.Label = "自定义 NTP (" + customTarget + ")"
				return *best
			}
		}
		nowMs := round2(float64(time.Now().UnixNano()) / 1e6)
		return ntpResult{
			Host:          customTarget,
			Label:         "自定义源不可达（已回退本机）",
			Source:        "local",
			OffsetMs:      0,
			RTTMs:         0,
			ServerEpochMs: nowMs,
			LocalEpochMs:  nowMs,
		}
	}

	if source == "system" || source == "local" {
		nowMs := round2(float64(time.Now().UnixNano()) / 1e6)
		return ntpResult{
			Host:          "local",
			Label:         "系统时钟",
			Source:        "local",
			OffsetMs:      0,
			RTTMs:         0,
			ServerEpochMs: nowMs,
			LocalEpochMs:  nowMs,
		}
	}

	if source == "http" {
		if res, err := queryHTTPTime(); err == nil {
			return res
		}
	}

	var candidates []ntpServerSpec
	if source == "" || source == "auto" {
		candidates = ntpServers
	} else {
		for _, srv := range ntpServers {
			if srv.ID == source || srv.Host == source {
				candidates = append(candidates, srv)
			}
		}
	}

	var errs []string
	for _, srv := range candidates {
		var best *ntpResult
		for i := 0; i < 2; i++ {
			res, err := querySNTP(srv.Host, 1800*time.Millisecond)
			if err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", srv.Host, err))
				break
			}
			if best == nil || res.RTTMs < best.RTTMs {
				copyRes := res
				best = &copyRes
			}
		}
		if best != nil {
			best.Label = srv.Label
			return *best
		}
	}

	if source == "" || source == "auto" {
		if res, err := queryHTTPTime(); err == nil {
			return res
		}
	}

	nowMs := round2(float64(time.Now().UnixNano()) / 1e6)
	return ntpResult{
		Host:          "local",
		Label:         "本机时钟（离线回退）",
		Source:        "local",
		OffsetMs:      0,
		RTTMs:         0,
		ServerEpochMs: nowMs,
		LocalEpochMs:  nowMs,
		Errors:        errs,
	}
}

func getLANIPs() []string {
	var ips []string
	seen := map[string]bool{}

	if conn, err := net.DialTimeout("udp", "223.5.5.5:80", 800*time.Millisecond); err == nil {
		if udpAddr, ok := conn.LocalAddr().(*net.UDPAddr); ok && udpAddr.IP != nil {
			ip := udpAddr.IP.To4()
			if ip != nil && !ip.IsLoopback() {
				s := ip.String()
				ips = append(ips, s)
				seen[s] = true
			}
		}
		_ = conn.Close()
	}

	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			ip := ipNet.IP.To4()
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			s := ip.String()
			if !seen[s] {
				ips = append(ips, s)
				seen[s] = true
			}
		}
	}
	return ips
}

func findChromiumBrowser() string {
	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("LocalAppData"), "Google", "Chrome", "Application", "chrome.exe"),
	}
	for _, p := range candidates {
		if p != "" {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return ""
}

func openAppWindow(url string) {
	switch runtime.GOOS {
	case "windows":
		if browser := findChromiumBrowser(); browser != "" {
			cmd := exec.Command(browser, "--app="+url, "--window-size=960,820")
			if err := cmd.Start(); err == nil {
				return
			}
		}
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		macBrowsers := []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		}
		for _, b := range macBrowsers {
			if _, err := os.Stat(b); err == nil {
				cmd := exec.Command(b, "--app="+url, "--window-size=960,820")
				if err := cmd.Start(); err == nil {
					return
				}
			}
		}
		_ = exec.Command("open", url).Start()
	default:
		_ = exec.Command("xdg-open", url).Start()
	}
}

func writeJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_ = json.NewEncoder(w).Encode(payload)
}

func main() {
	portFlag := flag.Int("port", 8765, "HTTP 监听端口")
	noBrowser := flag.Bool("no-browser", false, "启动时不自动打开窗口")
	flag.Parse()

	var listener net.Listener
	var boundPort int
	var err error
	for p := *portFlag; p < *portFlag+15; p++ {
		listener, err = net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", p))
		if err == nil {
			boundPort = p
			break
		}
	}
	if listener == nil {
		fmt.Fprintf(os.Stderr, "无法监听端口 %d-%d: %v\n", *portFlag, *portFlag+14, err)
		os.Exit(1)
	}

	mux := http.NewServeMux()

	mux.HandleFunc("/api/ntp", func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		src := r.URL.Query().Get("source")
		custom := r.URL.Query().Get("custom")
		res := queryBySource(src, custom)
		res.ServerNowMs = round2(float64(time.Now().UnixNano())/1e6 + res.OffsetMs)
		res.ProcessingMs = round2(time.Since(start).Seconds() * 1000.0)
		writeJSON(w, res)
	})

	mux.HandleFunc("/api/info", func(w http.ResponseWriter, r *http.Request) {
		lanIPs := getLANIPs()
		lanURLs := make([]string, 0, len(lanIPs))
		for _, ip := range lanIPs {
			lanURLs = append(lanURLs, fmt.Sprintf("http://%s:%d", ip, boundPort))
		}
		writeJSON(w, map[string]any{
			"port":      boundPort,
			"local_url": fmt.Sprintf("http://127.0.0.1:%d", boundPort),
			"lan_urls":  lanURLs,
		})
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Access-Control-Allow-Origin", "*")

		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" || path == "index.html" {
			data, readErr := embeddedFiles.ReadFile("index.html")
			if readErr != nil {
				http.Error(w, "index.html missing", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(data)
			return
		}
		if path == "manifest.json" {
			data, readErr := embeddedFiles.ReadFile("manifest.json")
			if readErr != nil {
				http.Error(w, "manifest.json missing", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
			_, _ = w.Write(data)
			return
		}
		http.NotFound(w, r)
	})

	localURL := fmt.Sprintf("http://127.0.0.1:%d", boundPort)
	lanIPs := getLANIPs()

	fmt.Println("========================================================")
	fmt.Println("  高精度网络对时 · 开售倒计时提醒（Windows 单文件版）")
	fmt.Println("========================================================")
	fmt.Printf("  本机访问地址   : %s\n", localURL)
	for _, ip := range lanIPs {
		fmt.Printf("  安卓同Wi-Fi访问: http://%s:%d\n", ip, boundPort)
	}
	fmt.Println("--------------------------------------------------------")
	fmt.Println("  保持此窗口运行即可持续提供毫秒级 UDP NTP 对时。")
	fmt.Println("  直接关闭此窗口或按 Ctrl+C 可退出程序。")
	fmt.Println("========================================================")

	if !*noBrowser {
		go func() {
			time.Sleep(350 * time.Millisecond)
			openAppWindow(localURL)
		}()
	}

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	if err := srv.Serve(listener); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "服务异常退出: %v\n", err)
		os.Exit(1)
	}
}
