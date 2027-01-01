package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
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
func printResult(out io.Writer, r result, format string, batch, first bool) {
	if format == "json" || format == "jsonl" {
		if format == "json" && batch && !first {
			fmt.Fprint(out, ",")
		}
		_ = json.NewEncoder(out).Encode(r)
		return
	}
	if batch {
		if !first {
			fmt.Fprintln(out)
		}
		fmt.Fprintf(out, "---- %s ----\n", cut(flatten(r.URL), 1024))
	}
	if r.Text != "" {
		fmt.Fprintln(out, r.Text)
	}
	if len(r.Signals) != 0 {
		fmt.Fprintln(os.Stderr, "yian:", strings.Join(r.Signals, ", "))
	}
	if !r.OK {
		fmt.Fprintln(os.Stderr, "yian:", r.Error, flatten(r.Detail))
	}
}

func main() {
	if len(os.Args) >= 2 && os.Args[1] == "--internal-page" {
		workerMain(os.Args[2:])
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
	flag.StringVar(&j.Format, "format", "text", "text / md / doc-md / json / jsonl")
	flag.StringVar(&j.Select, "select", "", "提取匹配的 CSS 节点")
	flag.BoolVar(&j.WantOutline, "outline", false, "仅列出可见 h1–h3 目录（JSON 或 JSONL）")
	flag.Func("section", "按目录序号精读章节（从 1 开始）", j.setSection)
	flag.Func("if-content-sha256", "精读时要求目录页的内容摘要仍匹配", j.setContentHash)
	flag.StringVar(&j.Expect, "expect", "", "正文必须包含指定文字")
	flag.StringVar(&j.Click, "click", "", "JS 模式触发匹配元素的 click 事件")
	flag.BoolVar(&j.ReducedMotion, "experiment-reduced-motion", false, "仅在已选择的 JS 模式发送减弱动态效果偏好（实验）")
	flag.StringVar(&j.Session, "session", "", "独立会话名，仅同源，Cookie 明文保存")
	flag.StringVar(&j.Submit, "submit", "", "选择一个表单并明确提交")
	flag.StringVar(&fields, "fields", "", "表单 JSON 文件，- 表示 stdin")
	flag.BoolVar(&j.Interactive, "interactive", false, "人工终端填表、确认或刷新验证页")
	flag.BoolVar(&j.Links, "links", false, "JSON 附带正文链接")
	flag.BoolVar(&j.ReportCoverage, "report-coverage", false, "JSON 标明静态正文提取范围是否完整")
	flag.BoolVar(&j.ImageIndex, "image-index", false, "静态正文图片引用（仅显示，不取图，最多 20 条）")
	flag.BoolVar(&j.Local, "local", false, "仅访问本机回环地址，用于自测")
	flag.StringVar(&j.Proxy, "proxy", "", "覆盖系统代理，仅接受无凭据的 http://127.0.0.1:端口；账号密码请使用 HTTPS_PROXY / HTTP_PROXY 环境变量")
	flag.BoolVar(&j.RequireProxy, "require-proxy", false, "强制代理（或设置 YIAN_REQUIRE_PROXY=1），未配置或命中 NO_PROXY 时停止。代理必须在解析后阻止内网地址")
	flag.BoolVar(&j.NoRedirect, "no-redirect", false, "拒绝所有 HTTP 重定向（包括子资源）")
	flag.StringVar(&batch, "batch", "", "每行一个网址，- 表示 stdin")
	flag.IntVar(&jobs, "j", 0, "并发数，静态最多 4，动态最多 2")
	flag.IntVar(&j.MiB, "mem", 0, "每个工作进程 RSS 监控阈值 MiB")
	flag.IntVar(&j.Bytes, "bytes", 0, "每页所有响应正文累计字节预算")
	flag.DurationVar(&j.Timeout, "timeout", 12*time.Second, "每页总时限，交互默认 180s")
	flag.DurationVar(&j.JSBudget, "js-time", 4*time.Second, "每次导航脚本时限，含脚本网络请求")
	flag.DurationVar(&j.Wait, "wait", 500*time.Millisecond, "定时任务最多等多久，队列空立即退出")
	var owner int
	var permit *os.File
	flag.Func("permit-fd", "单页宿主的逐次请求许可通道", func(value string) error {
		if permit != nil {
			return errors.New("duplicate permit-fd")
		}
		var err error
		permit, err = permitSocket(value)
		return err
	})
	flag.Func("cancel-fd", "继承的只读取消管道，写端关闭即停止", func(value string) error {
		if owner != 0 {
			return errors.New("duplicate cancel-fd")
		}
		var err error
		owner, err = ownerPipe(value)
		return err
	})
	flag.Parse()
	if permit != nil && (owner == 0 || batch != "" || flag.NArg() != 1 || j.Interactive || showConfig || showVersion) {
		die("--permit-fd requires --cancel-fd and one non-interactive URL")
	}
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
	if j.Format != "json" && j.Format != "jsonl" && j.Format != "text" && !j.markdown() {
		die("unknown format")
	}
	if j.Click != "" && j.Mode != "js" {
		die("--click requires --mode js")
	}
	if j.ReducedMotion && (j.Mode != "js" || j.Session != "" || j.Interactive || j.Submit != "") {
		die("--experiment-reduced-motion requires anonymous --mode js")
	}
	if j.WantOutline {
		explicitFormat := false
		flag.Visit(func(f *flag.Flag) {
			if f.Name == "format" {
				explicitFormat = true
			}
		})
		if !explicitFormat {
			j.Format = "json"
		}
	}
	if msg := j.checkReadingMode(); msg != "" {
		die(msg)
	}
	if j.ImageIndex && (j.Mode != "static" || j.readingMode() || j.Select != "" ||
		j.Interactive || j.Submit != "" || j.Session != "" || (j.Format != "json" && j.Format != "jsonl")) {
		die("--image-index requires anonymous static article JSON or JSONL")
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
	if msg := j.applyProxyPolicy(); msg != "" {
		die(msg)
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
	var life *lifetime
	if j.Interactive && owner != 0 {
		die("--cancel-fd requires non-interactive mode")
	}
	if !j.Interactive {
		life = watchOwner(owner, permit)
		signals := make(chan os.Signal, 1)
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		go func() {
			select {
			case <-signals:
				life.stop()
			case <-life.ctx.Done():
			}
			// Last resort for a blocked user-supplied input or output descriptor.
			<-life.ctx.Done()
			time.Sleep(180 * time.Millisecond)
			os.Exit(1)
		}()
		if !life.admit(nil) {
			os.Exit(1)
		}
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
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		r := superviseUntil(jobURL(j, urls[0]), ctx, nil)
		_ = term.Restore(int(t.Fd()), saved)
		stop()
		t.Close()
		printResult(os.Stdout, r, j.Format, false, true)
		if !r.OK {
			os.Exit(1)
		}
		return
	}
	out := life.output(j.Timeout)
	array := len(urls) > 1 || batch != ""
	if array && j.Format == "json" {
		fmt.Fprintln(out, "[")
	}
	failed := false
	run := stopOnRateLimit(urls, j, func(i int) result {
		return superviseUntil(jobURL(j, urls[i]), life.ctx, life)
	})
	ordered(life, len(urls), jobs, func() int { return capacity(jobs, j.MiB) },
		run,
		func(i int, r result) {
			printResult(out, r, j.Format, array, i == 0)
			if !r.OK {
				failed = true
			}
		})
	if array && j.Format == "json" {
		fmt.Fprintln(out, "]")
	}
	if failed || !life.admit(nil) {
		os.Exit(1)
	}
}
func jobURL(j job, s string) job { j.URL = s; return j }
