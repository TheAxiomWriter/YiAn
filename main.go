package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"
)

type profile struct{ jobs, jsJobs, cpu, staticMem, dynamicMem, bodyMiB int }

var profiles = map[string]profile{
	"muse":   {1, 1, 1, 96, 192, 2},
	"dot":    {3, 2, 2, 120, 240, 4},
	"gemini": {2, 1, 1, 104, 192, 3},
}

func defaultProfile() string {
	if x := os.Getenv("YIAN_PROFILE"); x != "" {
		return x
	}
	base := filepath.Base(os.Args[0])
	if x, ok := strings.CutPrefix(base, "yian-"); ok {
		if _, found := profiles[x]; found {
			return x
		}
	}
	return "muse"
}

// Profiles set defaults. Reduce parallelism if other applications
// consume memory. Do not count swap as spare RAM.
func capacity(wanted, mib int) int {
	if wanted <= 1 {
		return 1
	}
	available := int64(1 << 30)
	if b, e := os.ReadFile("/proc/meminfo"); e == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "MemAvailable:") {
				k, _ := strconv.ParseInt(strings.Fields(line)[1], 10, 64)
				if k > 0 {
					available = k / 1024
				}
				break
			}
		}
	}
	read := func(path string) int64 {
		b, _ := os.ReadFile(path)
		n, _ := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		return n
	}
	if cap := read("/sys/fs/cgroup/memory.max"); cap > 0 {
		available = min(available, (cap-read("/sys/fs/cgroup/memory.current"))>>20)
	}
	return max(1, min(wanted, int((available-160)/int64(mib+24))))
}

func die(msg string) {
	fmt.Fprintln(os.Stderr, "yian:", msg)
	os.Exit(2)
}
func input(path string) (io.ReadCloser, error) {
	if path == "-" {
		return io.NopCloser(os.Stdin), nil
	}
	return os.Open(path)
}
func loadFields(path string) (map[string]string, error) {
	f, e := input(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	buf, e := limited(f, 64<<10)
	if e != nil {
		return nil, e
	}
	var m map[string]string
	if json.Unmarshal(buf, &m) != nil || m == nil {
		return nil, errors.New("fields must be a JSON object of strings")
	}
	return m, nil
}
func printResult(r result, format string, batch, first bool) {
	if format == "json" || format == "jsonl" {
		if format == "json" && batch && !first {
			fmt.Print(",")
		}
		_ = json.NewEncoder(os.Stdout).Encode(r)
		return
	}
	if batch {
		if !first {
			fmt.Println()
		}
		fmt.Printf("---- %s ----\n", cut(flatten(r.URL), 1024))
	}
	if r.Text != "" {
		fmt.Println(r.Text)
	}
	if len(r.Signals) != 0 {
		fmt.Fprintln(os.Stderr, "yian:", strings.Join(r.Signals, ", "))
	}
	if !r.OK {
		fmt.Fprintln(os.Stderr, "yian:", r.Error, flatten(r.Detail))
	}
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--internal-page" {
		workerMain()
		return
	}
	runtime.GOMAXPROCS(2)
	debug.SetMemoryLimit(48 << 20)
	var j job
	var name, batch, fields string
	var jobs int
	var showVersion, showConfig bool
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "易安 YiAn · Linux x86_64 文本浏览器\n用法  yian [选项] URL...  或  yian [选项] --batch 文件名")
		flag.PrintDefaults()
	}
	flag.BoolVar(&showVersion, "version", false, "打印版本")
	flag.BoolVar(&showConfig, "config", false, "显示本次资源配置，不访问网页")
	flag.StringVar(&name, "profile", defaultProfile(), "资源预设 muse / gemini / dot")
	flag.StringVar(&j.Mode, "mode", "static", "static 不运行脚本，js 仅用于信任页面")
	flag.StringVar(&j.Format, "format", "text", "text / md / json / jsonl")
	flag.StringVar(&j.Select, "select", "", "提取匹配的 CSS 节点")
	flag.StringVar(&j.Expect, "expect", "", "正文必须包含指定文字")
	flag.StringVar(&j.Click, "click", "", "JS 模式触发匹配元素的 click 事件")
	flag.StringVar(&j.Session, "session", "", "独立会话名，仅同源，Cookie 明文保存")
	flag.StringVar(&j.Submit, "submit", "", "选择一个表单并明确提交")
	flag.StringVar(&fields, "fields", "", "表单 JSON 文件，- 表示 stdin")
	flag.BoolVar(&j.Interactive, "interactive", false, "人工终端填表、确认或刷新验证页")
	flag.BoolVar(&j.Links, "links", false, "JSON 附带正文链接")
	flag.BoolVar(&j.Local, "local", false, "仅访问本机回环地址，用于自测")
	flag.StringVar(&j.Proxy, "proxy", "", "覆盖系统代理，仅接受无凭据的 http://127.0.0.1:端口；账号密码请使用 HTTPS_PROXY / HTTP_PROXY 环境变量")
	flag.BoolVar(&j.RequireProxy, "require-proxy", false, "所有请求必须通过代理，未配置或匹配 NO_PROXY 时停止")
	flag.StringVar(&batch, "batch", "", "每行一个网址，- 表示 stdin")
	flag.IntVar(&jobs, "j", 0, "并发数，静态最多 4，动态最多 2")
	flag.IntVar(&j.MiB, "mem", 0, "每个工作进程 RSS 监控阈值 MiB")
	flag.IntVar(&j.Bytes, "bytes", 0, "每页所有响应正文累计字节预算")
	flag.DurationVar(&j.Timeout, "timeout", 12*time.Second, "每页总时限，交互默认 180s")
	flag.DurationVar(&j.JSBudget, "js-time", 4*time.Second, "每次导航脚本时限，含脚本网络请求")
	flag.DurationVar(&j.Wait, "wait", 500*time.Millisecond, "定时任务最多等多久，队列空立即退出")
	flag.Parse()
	if showVersion {
		fmt.Println("易安 YiAn", version, runtime.GOOS, runtime.GOARCH, runtime.Version())
		return
	}
	name = strings.ToLower(name)
	pr, ok := profiles[name]
	if !ok {
		die("unknown profile (choose muse, gemini or dot)")
	}
	if j.Mode != "static" && j.Mode != "js" {
		die("unknown mode")
	}
	if j.Format != "json" && j.Format != "jsonl" && j.Format != "text" && j.Format != "md" {
		die("unknown format")
	}
	if j.Click != "" && j.Mode != "js" {
		die("--click requires --mode js")
	}
	j.CPU = pr.cpu
	if jobs == 0 {
		jobs = pr.jobs
		if j.Mode == "js" {
			jobs = pr.jsJobs
		}
		if j.Session != "" || j.Interactive || j.Submit != "" {
			jobs = 1
		}
	}
	if j.Bytes == 0 {
		j.Bytes = pr.bodyMiB << 20
	}
	if j.MiB == 0 {
		j.MiB = pr.staticMem
		if j.Mode == "js" {
			j.MiB = pr.dynamicMem
		}
	}
	if j.Interactive {
		specified := false
		flag.Visit(func(f *flag.Flag) {
			if f.Name == "timeout" {
				specified = true
			}
		})
		if !specified {
			j.Timeout = 180 * time.Second
		}
	}
	if jobs < 1 || jobs > 4 || (j.Mode == "js" && jobs > 2) || (j.Session != "" && jobs != 1) {
		die("invalid concurrency; named sessions require -j 1")
	}
	if j.MiB < 32 || j.MiB > 384 || j.Bytes < 1024 || j.Bytes > 8<<20 || j.Timeout < 100*time.Millisecond || j.Timeout > 10*time.Minute || j.JSBudget < 10*time.Millisecond || j.JSBudget > 60*time.Second || j.Wait < 0 || j.Wait > 30*time.Second {
		die("invalid resource budget")
	}
	if j.RequireProxy && j.Local {
		die("--local and --require-proxy cannot be combined")
	}
	if j.Proxy != "" {
		u, e := url.Parse(j.Proxy)
		if e != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || j.Local || proxyState(j.Proxy) == "invalid" {
			die("proxy must be http://127.0.0.1:PORT without credentials and cannot use --local")
		}
	} else if !j.Local {
		j.EnvProxy = systemProxy()
	}
	jobs = capacity(jobs, j.MiB)
	if showConfig {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"profile": name, "mode": j.Mode, "jobs": jobs, "cpu_per_worker": j.CPU, "worker_mib": j.MiB, "max_bytes": j.Bytes, "timeout": j.Timeout.String(), "js_time": j.JSBudget.String(), "wait": j.Wait.String(), "proxy": j.proxySummary()})
		return
	}
	urls := flag.Args()
	if batch != "" {
		if len(urls) > 0 {
			die("choose --batch or URL arguments")
		}
		f, e := input(batch)
		if e != nil {
			die(e.Error())
		}
		scanner := bufio.NewScanner(io.LimitReader(f, (4<<20)+1))
		consumed := 0
		for scanner.Scan() {
			consumed += len(scanner.Bytes()) + 1
			if consumed >= 4<<20 {
				die("batch too large")
			}
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if len(line) > 8192 || len(urls) >= 10000 {
				die("batch limit exceeded")
			}
			urls = append(urls, line)
		}
		f.Close()
		if scanner.Err() != nil {
			die("invalid batch input")
		}
	}
	if len(urls) == 0 {
		flag.Usage()
		os.Exit(2)
	}
	if (j.Interactive || j.Submit != "" || j.Click != "") && (batch != "" || len(urls) != 1) {
		die("actions require one URL")
	}
	if j.Interactive && (j.Submit != "" || j.Click != "") {
		die("manual and automatic actions cannot be combined")
	}
	if fields != "" {
		if j.Submit == "" {
			die("--fields requires --submit")
		}
		vals, e := loadFields(fields)
		if e != nil {
			die(e.Error())
		}
		j.Fields = vals
	}
	if j.Interactive {
		t, e := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if e != nil {
			die("no controlling terminal")
		}
		saved, e := term.GetState(int(t.Fd()))
		if e != nil {
			die("cannot read terminal state")
		}
		r := supervise(jobURL(j, urls[0]))
		_ = term.Restore(int(t.Fd()), saved)
		t.Close()
		printResult(r, j.Format, false, true)
		if !r.OK {
			os.Exit(1)
		}
		return
	}
	array := len(urls) > 1 || batch != ""
	if array && j.Format == "json" {
		fmt.Println("[")
	}
	failed := false
	// Bounded windows keep output in input order, including failed entries.
	for i := 0; i < len(urls); {
		active := min(len(urls)-i, capacity(jobs, j.MiB))
		window := urls[i : i+active]
		results := make([]result, len(window))
		var wg sync.WaitGroup
		for k, raw := range window {
			wg.Add(1)
			go func() { defer wg.Done(); results[k] = supervise(jobURL(j, raw)) }()
		}
		wg.Wait()
		for k, r := range results {
			printResult(r, j.Format, array, i+k == 0)
			if !r.OK {
				failed = true
			}
		}
		i += active
	}
	if array && j.Format == "json" {
		fmt.Println("]")
	}
	if failed {
		os.Exit(1)
	}
}
func jobURL(j job, s string) job { j.URL = s; return j }
