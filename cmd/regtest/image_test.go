package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"gptrgtry/internal/auth"
	"gptrgtry/internal/imgapi"
)

// captureStdout 捕获 os.Stdout 的输出。
//
// emitTokens / progress 都直接写 os.Stdout,测试要断言「stdout 里有什么」
// 就得先把 os.Stdout 换成管道。
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	orig := os.Stdout
	os.Stdout = w
	done := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, r)
		done <- buf.String()
	}()
	// ⚠️ 恢复必须放进 defer:fn panic 时不恢复的话,
	// os.Stdout 会一直指着这个管道(还会被 GC 关掉)⇒ 整个测试进程的输出都没了。
	// 重复 Close 无害(错误被忽略)。
	defer func() {
		os.Stdout = orig
		_ = w.Close()
	}()
	fn()
	_ = w.Close() // 先关写端,读端才会 EOF
	out := <-done
	_ = r.Close()
	return out
}

// captureStderr 捕获 os.Stderr 的输出(提示与告警都走 stderr)。
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	orig := os.Stderr
	os.Stderr = w
	done := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, r)
		done <- buf.String()
	}()
	// ⚠️ 恢复必须放进 defer(理由同 captureStdout)。
	defer func() {
		os.Stderr = orig
		_ = w.Close()
	}()
	fn()
	_ = w.Close()
	out := <-done
	_ = r.Close()
	return out
}

// 从模板 id 和 device id 组出 imgapi.Config;参数不合法时返回错误。
func TestBuildImageConfig(t *testing.T) {
	if _, err := buildImageConfig("1", "device-under-test", "test-token", ""); err != nil {
		t.Fatalf("buildImageConfig: %v", err)
	}
	if _, err := buildImageConfig("999999", "d", "t", ""); err == nil {
		t.Error("不存在的模板 id 应该报错")
	}
	if _, err := buildImageConfig("1", "", "t", ""); err == nil {
		t.Error("空 device id 应该报错")
	}
	if _, err := buildImageConfig("1", "d", "", ""); err == nil {
		t.Error("空 token 应该报错")
	}
	if _, err := buildImageConfig("abc", "d", "t", ""); err == nil {
		t.Error("非数字模板 id 应该报错")
	}
}

// -image 必须优先于 -refresh-token 被选中 ——
// 命令行同时给两个时,跑的是生图而不是换 token。
func TestResolveAction_ImageWins(t *testing.T) {
	o := options{doImage: true, refreshToken: "rt"}
	if got := o.resolveAction(); got != actionImage {
		t.Errorf("resolveAction() = %v, want actionImage", got)
	}
}

// -image 不需要邮箱。
func TestValidate_ImageNeedsNoEmail(t *testing.T) {
	o := options{doImage: true, deviceID: "d", fingerprintID: "1", imageToken: "t"}
	if err := o.validate(); err != nil {
		t.Errorf("validate: %v", err)
	}
}

// -image 必须要 device-id:它进 25 字段 [14] 与 oai-device-id 头,
// 缺了就是「换了一台设备登这个号」。
func TestValidate_ImageNeedsDeviceID(t *testing.T) {
	o := options{doImage: true, fingerprintID: "1", imageToken: "t"}
	if err := o.validate(); err == nil {
		t.Error("只给 -image 不给 -device-id 应该报错")
	}
}

// -image 必须要 fingerprint-id:指纹模板是**按账号绑定**的,
// 给个静默的默认值就可能让同一个号换一套画像。
func TestValidate_ImageNeedsFingerprintID(t *testing.T) {
	o := options{doImage: true, deviceID: "d", imageToken: "t"}
	if err := o.validate(); err == nil {
		t.Error("只给 -image 不给 -fingerprint-id 应该报错")
	}
}

// 给了 -fingerprint-id 就不该再报错。
func TestValidate_ImageWithFingerprintID(t *testing.T) {
	o := options{doImage: true, deviceID: "d", fingerprintID: "1", imageToken: "t"}
	if err := o.validate(); err != nil {
		t.Errorf("validate: %v", err)
	}
}

// -image 与 -watch 互斥:resolveAction 一看到 -image 就返回 actionImage,
// -watch 会被**静默忽略** —— 那正是本仓库踩过的坑(参数被忽略后跑去干别的事)。
func TestValidate_ImageAndWatchMutuallyExclusive(t *testing.T) {
	o := options{doImage: true, deviceID: "d", fingerprintID: "1", imageToken: "t", refreshToken: "rt", watchMinutes: 1}
	if err := o.validate(); err == nil {
		t.Error("-image 与 -watch 同时给应该报错")
	}
}

// -image 只做生图,不建号不登录。
func TestValidate_ImageAndLoginMutuallyExclusive(t *testing.T) {
	o := options{doImage: true, deviceID: "d", fingerprintID: "1", imageToken: "t", doLogin: true, email: "user@example.com"}
	if err := o.validate(); err == nil {
		t.Error("-image 与 -login 同时给应该报错")
	}
}

// 池子的出口是轮着取的,跟账号没有绑定关系 ——
// 用它发带账号身份的生图请求,上游会看到「同一账号换了出口」。
func TestValidate_ImageRejectsProxyPool(t *testing.T) {
	o := options{doImage: true, deviceID: "d", fingerprintID: "1", imageToken: "t", proxyFile: "pool.txt"}
	if err := o.validate(); err == nil {
		t.Error("-image 与 -proxy-file 同时给应该报错")
	}
	o = options{doImage: true, deviceID: "d", fingerprintID: "1", imageToken: "t", proxyAPI: "http://pool.example/api"}
	if err := o.validate(); err == nil {
		t.Error("-image 与 -proxy-api 同时给应该报错")
	}
}

// 粘性网关必须有身份:空邮箱派生出来的是**常量**身份,
// 所有账号共用一个出口,与「一号一出口」正好相反。
func TestValidate_ImageStickyNeedsIdentity(t *testing.T) {
	o := options{doImage: true, deviceID: "d", fingerprintID: "1", imageToken: "t", proxySticky: "http://gw.example:8080"}
	if err := o.validate(); err == nil {
		t.Error("-image 用 -proxy-sticky 却没给身份应该报错")
	}
}

// 给了身份(显式 account 或邮箱)就不该报错。
func TestValidate_ImageStickyWithIdentity(t *testing.T) {
	o := options{doImage: true, deviceID: "d", fingerprintID: "1", imageToken: "t",
		proxySticky: "http://gw.example:8080", proxyAccount: "acct-1"}
	if err := o.validate(); err != nil {
		t.Errorf("validate: %v", err)
	}
	o = options{doImage: true, deviceID: "d", fingerprintID: "1", imageToken: "t",
		proxySticky: "http://gw.example:8080", email: "user@example.com"}
	if err := o.validate(); err != nil {
		t.Errorf("validate: %v", err)
	}
}

// 上游给的文件名带 "../" 时,必须落回 outDir 内。
func TestWriteImageFiles_TraversalStaysInOutDir(t *testing.T) {
	dir := t.TempDir()
	outDir := filepath.Join(dir, "out")
	paths, err := writeImageFiles(outDir, []imgapi.Image{{Filename: "../../evil.png", Data: []byte("x")}})
	if err != nil {
		t.Fatalf("writeImageFiles: %v", err)
	}
	if len(paths) != 1 {
		t.Fatalf("写了 %d 个文件,想要 1", len(paths))
	}
	if !strings.HasPrefix(paths[0], outDir+string(os.PathSeparator)) {
		t.Errorf("路径 %q 跑出 outDir %q 了", paths[0], outDir)
	}
	// 上一层也不能有文件。
	if _, err := os.Stat(filepath.Join(dir, "evil.png")); !os.IsNotExist(err) {
		t.Errorf("文件写到了 outDir 外面:%v", err)
	}
}

// 上游给的文件名带子目录时,不能报错(图已经生成、额度已经花掉了)。
func TestWriteImageFiles_SubDirFilenameDoesNotFail(t *testing.T) {
	dir := t.TempDir()
	outDir := filepath.Join(dir, "out")
	paths, err := writeImageFiles(outDir, []imgapi.Image{{Filename: "sub/evil.png", Data: []byte("x")}})
	if err != nil {
		t.Fatalf("writeImageFiles: %v", err)
	}
	if len(paths) != 1 {
		t.Fatalf("写了 %d 个文件,想要 1", len(paths))
	}
	if !strings.HasPrefix(paths[0], outDir+string(os.PathSeparator)) {
		t.Errorf("路径 %q 跑出 outDir %q 了", paths[0], outDir)
	}
	// 文件必须**直接**落在 outDir 里(子目录那一层被去掉了)。
	if filepath.Dir(paths[0]) != outDir {
		t.Errorf("路径 %q 不在 outDir %q 的直接下一层", paths[0], outDir)
	}
	if _, err := os.Stat(paths[0]); err != nil {
		t.Errorf("文件没落盘: %v", err)
	}
}

// 上游给的是绝对路径时,同样必须落回 outDir 内。
func TestWriteImageFiles_AbsolutePathStaysInOutDir(t *testing.T) {
	dir := t.TempDir()
	outDir := filepath.Join(dir, "out")
	paths, err := writeImageFiles(outDir, []imgapi.Image{{Filename: "/etc/passwd", Data: []byte("x")}})
	if err != nil {
		t.Fatalf("writeImageFiles: %v", err)
	}
	if !strings.HasPrefix(paths[0], outDir+string(os.PathSeparator)) {
		t.Errorf("路径 %q 跑出 outDir %q 了", paths[0], outDir)
	}
	if filepath.Dir(paths[0]) != outDir {
		t.Errorf("路径 %q 不在 outDir %q 的直接下一层", paths[0], outDir)
	}
}

// 上游没给文件名时用兜底名。
func TestWriteImageFiles_EmptyNameFallsBack(t *testing.T) {
	dir := t.TempDir()
	outDir := filepath.Join(dir, "out")
	paths, err := writeImageFiles(outDir, []imgapi.Image{{Filename: "", Data: []byte("x")}})
	if err != nil {
		t.Fatalf("writeImageFiles: %v", err)
	}
	if filepath.Base(paths[0]) != "image_1.png" {
		t.Errorf("兜底名 = %q,想要 image_1.png", filepath.Base(paths[0]))
	}
}

// outDir 不存在时要能建出来。
func TestWriteImageFiles_CreatesOutDir(t *testing.T) {
	dir := t.TempDir()
	outDir := filepath.Join(dir, "a", "b", "out")
	paths, err := writeImageFiles(outDir, []imgapi.Image{{Filename: "a.png", Data: []byte("x")}})
	if err != nil {
		t.Fatalf("writeImageFiles: %v", err)
	}
	if _, err := os.Stat(paths[0]); err != nil {
		t.Errorf("文件没落盘: %v", err)
	}
}

// 输出目录为空时必须报错(不能写到当前目录里去)。
func TestWriteImageFiles_RejectsEmptyOutDir(t *testing.T) {
	if _, err := writeImageFiles("", []imgapi.Image{{Filename: "a.png", Data: []byte("x")}}); err == nil {
		t.Error("输出目录为空应该报错")
	}
}

// -json 时 stdout 必须是**合法 JSON**,而且里面带着新的 refresh_token。
func TestEmitRefreshedTokens_JSON(t *testing.T) {
	o := options{asJSON: true}
	resp := &auth.RefreshResponse{TokenResponse: auth.TokenResponse{
		AccessToken:  "AT-NEW",
		RefreshToken: "RT-NEW",
		IDToken:      "IT-NEW",
	}}
	out := captureStdout(t, func() {
		if err := emitRefreshedTokens(o, resp); err != nil {
			t.Errorf("emitRefreshedTokens: %v", err)
		}
	})
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("stdout 不是合法 JSON: %v (%q)", err, out)
	}
	if m["refresh_token"] != "RT-NEW" {
		t.Errorf("stdout 里的 refresh_token = %v,想要 RT-NEW", m["refresh_token"])
	}
}

// 非 -json 时 stdout 里要有新的 refresh_token。
func TestEmitRefreshedTokens_Text(t *testing.T) {
	o := options{}
	resp := &auth.RefreshResponse{TokenResponse: auth.TokenResponse{
		AccessToken:  "AT-NEW",
		RefreshToken: "RT-NEW",
		IDToken:      "IT-NEW",
	}}
	out := captureStdout(t, func() {
		if err := emitRefreshedTokens(o, resp); err != nil {
			t.Errorf("emitRefreshedTokens: %v", err)
		}
	})
	if !strings.Contains(out, "RT-NEW") {
		t.Errorf("stdout 里没有新的 refresh_token:%q", out)
	}
}

// 服务端没轮换时**什么都不打** —— 打一个空值会把人误导。
func TestEmitRefreshedTokens_EmptyRefreshTokenPrintsNothing(t *testing.T) {
	resp := &auth.RefreshResponse{TokenResponse: auth.TokenResponse{AccessToken: "AT-NEW"}}
	out := captureStdout(t, func() {
		if err := emitRefreshedTokens(options{}, resp); err != nil {
			t.Errorf("emitRefreshedTokens: %v", err)
		}
	})
	if out != "" {
		t.Errorf("不该打印任何东西,却打印了 %q", out)
	}
}

// imageTestEnv 起一对假服务器:auth 域(换 token)与 chatgpt 域(额度+生图)。
//
// 返回的 options 已经把两个域指过去 —— 全程离线,不碰任何真实域名。
func imageTestEnv(t *testing.T, chatgpt http.HandlerFunc) options {
	t.Helper()

	authSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/accounts/oauth/token" {
			t.Errorf("auth 域打错了端点:%s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		// 服务端轮换 refresh_token:新的值只有这个响应里有。
		_, _ = w.Write([]byte(`{"access_token":"AT-NEW","refresh_token":"RT-NEW","id_token":"IT-NEW","token_type":"Bearer","expires_in":3600}`))
	}))
	t.Cleanup(authSrv.Close)

	chatgptSrv := httptest.NewServer(chatgpt)
	t.Cleanup(chatgptSrv.Close)

	return options{
		doImage:       true,
		refreshToken:  "RT-OLD",
		deviceID:      "device-under-test",
		fingerprintID: "1",
		prompt:        "a cat",
		authBaseURL:   authSrv.URL,
		imgBaseURL:    chatgptSrv.URL,
	}
}

// imageTestChatgptHandler 是标准生图假服务器的 handler:额度 + 一张图。
//
// ⚠️ file_name 故意带 "../"(F1):落盘必须落回 outDir 内。
// seen/mu 用来记录假服务器收到的路径(请求在别的 goroutine 里跑,得加锁)。
func imageTestChatgptHandler(t *testing.T, seen *[]string, mu *sync.Mutex) http.HandlerFunc {
	t.Helper()
	pngBytes := []byte("\x89PNG\r\n\x1a\nfake-image-bytes")
	return func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		*seen = append(*seen, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/backend-api/conversation/init":
			_, _ = w.Write([]byte(`{"limits_progress":[{"feature_name":"image_gen","remaining":7,"reset_after":"2026-12-08T00:00:00Z"}]}`))
		case "/backend-api/sentinel/chat-requirements/prepare":
			_, _ = w.Write([]byte(`{"persona":"p","prepare_token":"pt","proofofwork":{"required":false},"turnstile":{"required":false}}`))
		case "/backend-api/sentinel/chat-requirements/finalize":
			_, _ = w.Write([]byte(`{"token":"crt","expire_after":540}`))
		case "/backend-api/f/conversation/prepare":
			_, _ = w.Write([]byte(`{"conduit_token":"conduit-abc"}`))
		case "/backend-api/f/conversation":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"conversation_id\":\"conv-9\",\"message\":{\"content\":{\"content_type\":\"image_asset_pointer\",\"asset_pointer\":\"sediment://file_1\"}}}\n\n" +
				"data: [DONE]\n\n"))
		case "/backend-api/conversation/conv-9/attachment/file_1/download":
			w.Header().Set("Content-Type", "application/json")
			// ⚠️ file_name 带 "../":必须落回 outDir 内(F1)。
			_, _ = w.Write([]byte(`{"download_url":"http://` + r.Host +
				`/backend-api/estuary/content?id=file_1&sig=s","file_name":"../../evil.png","mime_type":"image/png"}`))
		case "/backend-api/estuary/content":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		default:
			t.Errorf("chatgpt 域打错了端点:%s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

// 端到端(离线):换 token → 额度 → 生图 → 落盘。
//
// 这是本卡最险的那条路径 ——「轮换后的 refresh_token 必须交出去」
// 在真实域名上没法测,只能靠这对假服务器。
func TestRunImage_EndToEndOffline(t *testing.T) {
	pngBytes := []byte("\x89PNG\r\n\x1a\nfake-image-bytes")
	var mu sync.Mutex
	var seen []string

	o := imageTestEnv(t, imageTestChatgptHandler(t, &seen, &mu))

	dir := t.TempDir()
	outDir := filepath.Join(dir, "out")
	o.outDir = outDir
	if err := o.validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}

	var err error
	stdout := captureStdout(t, func() {
		err = runImage(context.Background(), o)
	})
	if err != nil {
		t.Fatalf("runImage: %v", err)
	}

	// ⚠️ 轮换后的 refresh_token 必须交出去:命令行那个旧值已经作废了。
	if !strings.Contains(stdout, "RT-NEW") {
		t.Errorf("stdout 里没有新的 refresh_token:%q", stdout)
	}
	if strings.Contains(stdout, "RT-OLD") {
		t.Errorf("stdout 里不该出现旧的 refresh_token:%q", stdout)
	}

	// 图片真的落盘了,内容与假服务器给的一致。
	got, err := os.ReadFile(filepath.Join(outDir, "evil.png"))
	if err != nil {
		t.Fatalf("读图片: %v", err)
	}
	if string(got) != string(pngBytes) {
		t.Errorf("图片内容不对:%q", got)
	}
	// 没有跑到 outDir 外面去。
	if _, err := os.Stat(filepath.Join(dir, "evil.png")); !os.IsNotExist(err) {
		t.Errorf("文件写到了 outDir 外面:%v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	want := []string{"/backend-api/conversation/init", "/backend-api/f/conversation"}
	for _, w := range want {
		found := false
		for _, s := range seen {
			if s == w {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("假服务器没收到 %s,收到的路径:%v", w, seen)
		}
	}
}

// 上游出 0 张图时必须报错 —— 静默成功退出会让人以为图出来了。
func TestRunImage_NoImagesIsError(t *testing.T) {
	o := imageTestEnv(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/conversation/init":
			_, _ = w.Write([]byte(`{"limits_progress":[]}`))
		case "/backend-api/sentinel/chat-requirements/prepare":
			_, _ = w.Write([]byte(`{"persona":"p","prepare_token":"pt","proofofwork":{"required":false},"turnstile":{"required":false}}`))
		case "/backend-api/sentinel/chat-requirements/finalize":
			_, _ = w.Write([]byte(`{"token":"crt","expire_after":540}`))
		case "/backend-api/f/conversation/prepare":
			_, _ = w.Write([]byte(`{"conduit_token":"conduit-abc"}`))
		case "/backend-api/f/conversation":
			w.Header().Set("Content-Type", "text/event-stream")
			// 只有 [DONE],没有任何资产 ⇒ 0 张图。
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		default:
			t.Errorf("chatgpt 域打错了端点:%s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	o.outDir = filepath.Join(t.TempDir(), "out")

	var err error
	captureStdout(t, func() {
		err = runImage(context.Background(), o)
	})
	if err == nil {
		t.Fatal("上游出 0 张图应该报错,却成功退出了")
	}
	if !strings.Contains(err.Error(), "没有返回任何图片") {
		t.Errorf("错误信息没说清是 0 张图:%v", err)
	}
}

// N1 —— -fingerprint-id 的 flag 默认值必须是空。
//
// 指纹模板是按账号绑定的,给个静默的默认值(比如 1)会让
// 「号注册时用的不是模板 1」的操作者带着另一套画像去生图。
//
// ⚠️ 这条必须走 parseFlags:直接构造 options{} 是绕过去的,
// 咬不住「flag 默认值」本身。
func TestParseFlags_FingerprintIDHasNoSilentDefault(t *testing.T) {
	opts, err := parseFlags([]string{"-image"}, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags: %v", err)
	}
	if opts.fingerprintID != "" {
		t.Errorf("fingerprintID 默认值 = %q,想要空(指纹按账号绑定,不能默认)", opts.fingerprintID)
	}
}

// N2 —— -image -json 时 stdout 必须是**纯 JSON**,图片路径不许混进去。
//
// 这条约定(F2)在 runImage 全链路上要有回归保护:
// 把图片路径那行换成 fmt.Printf(直接进 stdout)时,这条测试必须变红。
func TestRunImage_EndToEndOfflineJSON(t *testing.T) {
	var mu sync.Mutex
	var seen []string

	o := imageTestEnv(t, imageTestChatgptHandler(t, &seen, &mu))
	o.asJSON = true
	o.outDir = filepath.Join(t.TempDir(), "out")

	var err error
	stdout := captureStdout(t, func() {
		err = runImage(context.Background(), o)
	})
	if err != nil {
		t.Fatalf("runImage: %v", err)
	}

	var m map[string]any
	if err := json.Unmarshal([]byte(stdout), &m); err != nil {
		t.Fatalf("stdout 不是合法 JSON: %v (%q)", err, stdout)
	}
	if m["refresh_token"] != "RT-NEW" {
		t.Errorf("stdout 里的 refresh_token = %v,想要 RT-NEW", m["refresh_token"])
	}
	// 图片路径在 stderr(stdout 只留 JSON)。
	//
	// ⚠️ 断言用的是**输出目录前缀**,不是上游给的文件名 ——
	// 上游给什么名字是上游的事,这条要证明的是「图片路径没进 stdout」。
	if strings.Contains(stdout, o.outDir) {
		t.Errorf("stdout 里不该有图片路径:%q", stdout)
	}
}

// N3 / I3 —— 上游给的文件名带非法字符 / Windows 保留名 / 结尾的点时,
// 必须净化后写成功(不能报错 —— 图已经生成、额度已经花掉了)。
//
// ⚠️ **断言的是「文件真的落盘了」,不是「写盘没报错」** ——
// Windows 设备名(CON/NUL/COM1…)写盘时 err=nil、os.Stat 也成功,
// 但目录里**一个文件都没有**(stat 的是设备,不是磁盘上的文件)
// ⇒ 图无声无息地丢了。
// 所以这里必须**列目录**(os.ReadDir)来断言。
//
// ⚠️ 中文名与合法名**要原样保留**,别被一起洗掉。
func TestWriteImageFiles_SanitizesBadNames(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		// 非法字符。
		{"a<b.png", "a_b.png"},
		// Windows 保留设备名(大小写都要挡住)。
		{"CON", "_CON"},
		{"con", "_con"},
		{"NUL.png", "_NUL.png"},
		{"aux", "_aux"},
		{"com1", "_com1"},
		{"com9", "_com9"},
		{"lpt1", "_lpt1"},
		{"lpt9", "_lpt9"},
		{"com1.png", "_com1.png"},
		// 多点名:第一个点之前是设备名就算。
		{"CON.tar.gz", "_CON.tar.gz"},
		{"NUL.tar.gz", "_NUL.tar.gz"},
		// 兜底名。
		{"..", "image_1.png"},
		{"trailing.", "trailing"},
		// 合法名:必须原样保留。
		{"auxiliary.txt", "auxiliary.txt"},
		{"COM10", "COM10"},
		{"COM0", "COM0"},
		{"LPT0", "LPT0"},
		{"普通名字.png", "普通名字.png"},
		{"with space.png", "with space.png"},
		{"a..b.png", "a..b.png"},
		{"image.1.png", "image.1.png"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			outDir := filepath.Join(t.TempDir(), "out")
			payload := []byte("image-bytes")
			paths, err := writeImageFiles(outDir, []imgapi.Image{{Filename: tc.name, Data: payload}})
			if err != nil {
				t.Fatalf("writeImageFiles(%q): %v", tc.name, err)
			}
			if len(paths) != 1 {
				t.Fatalf("写了 %d 个文件,想要 1", len(paths))
			}
			if got := filepath.Base(paths[0]); got != tc.want {
				t.Errorf("文件名 = %q,想要 %q", got, tc.want)
			}

			// ⚠️ 列目录断言「真的落盘了」——
			// 只断言「写盘没报错」抓不住设备名那一族(err=nil 但文件没落盘)。
			entries, err := os.ReadDir(outDir)
			if err != nil {
				t.Fatalf("列目录: %v", err)
			}
			if len(entries) != 1 {
				t.Fatalf("目录里有 %d 项,想要 1 项:%v", len(entries), entryNames(entries))
			}
			if entries[0].Name() != tc.want {
				t.Errorf("目录里的文件 = %q,想要 %q", entries[0].Name(), tc.want)
			}
			// 内容也要一致。
			got, err := os.ReadFile(filepath.Join(outDir, tc.want))
			if err != nil {
				t.Fatalf("读 %s: %v", tc.want, err)
			}
			if string(got) != string(payload) {
				t.Errorf("%s 的内容 = %q,想要 %q", tc.want, got, payload)
			}
		})
	}
}

// entryNames 把目录项的名字取出来(报错信息用)。
func entryNames(entries []os.DirEntry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// N4 —— 本批里两张同名图必须落成**两个**文件(不能互相覆盖)。
func TestWriteImageFiles_DuplicateNamesDontOverwrite(t *testing.T) {
	outDir := filepath.Join(t.TempDir(), "out")
	paths, err := writeImageFiles(outDir, []imgapi.Image{
		{Filename: "same.png", Data: []byte("first")},
		{Filename: "same.png", Data: []byte("second")},
	})
	if err != nil {
		t.Fatalf("writeImageFiles: %v", err)
	}
	if len(paths) != 2 {
		t.Fatalf("落了 %d 个文件,想要 2:%v", len(paths), paths)
	}
	if paths[0] == paths[1] {
		t.Fatalf("两个路径相同:%v", paths)
	}
	for i, want := range []string{"first", "second"} {
		got, err := os.ReadFile(paths[i])
		if err != nil {
			t.Fatalf("读 %s: %v", paths[i], err)
		}
		if string(got) != want {
			t.Errorf("%s 的内容 = %q,想要 %q", paths[i], got, want)
		}
	}
	// 磁盘上确实有两个文件。
	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatalf("读目录: %v", err)
	}
	if len(entries) != 2 {
		t.Errorf("目录里有 %d 个文件,想要 2", len(entries))
	}
}

// N5 —— 直连时也要说一声:
// 如果这个号当初是带代理注册的,这次生图就换了出口。
func TestRunImage_DirectConnectionNotice(t *testing.T) {
	var mu sync.Mutex
	var seen []string

	o := imageTestEnv(t, imageTestChatgptHandler(t, &seen, &mu))
	o.outDir = filepath.Join(t.TempDir(), "out")

	var err error
	stderr := captureStderr(t, func() {
		captureStdout(t, func() {
			err = runImage(context.Background(), o)
		})
	})
	if err != nil {
		t.Fatalf("runImage: %v", err)
	}
	if !strings.Contains(stderr, "直连") {
		t.Errorf("直连时应该有一条 stderr 提示,实际 stderr = %q", stderr)
	}
}

// N6 —— 身份模板不含 {account}/{email} 时必须报错:
// 渲染出来的是常量身份 ⇒ 所有账号共用一个出口(F3 的检查被绕过去了)。
func TestValidate_ImageStickyIdentityTemplateMustBindAccount(t *testing.T) {
	base := options{doImage: true, deviceID: "d", fingerprintID: "1", imageToken: "t",
		proxySticky: "http://gw.example:8080", proxyAccount: "acct-1"}

	// 模板只含 {platform} ⇒ 常量身份 ⇒ 报错。
	o := base
	o.proxyIdentity = "{platform}"
	if err := o.validate(); err == nil {
		t.Error("身份模板不含 {account}/{email} 应该报错")
	}
	// 模板含 {account} ⇒ 不报错。
	o = base
	o.proxyIdentity = "{account}"
	if err := o.validate(); err != nil {
		t.Errorf("validate: %v", err)
	}
	// 模板含 {email} 但没给邮箱 ⇒ 渲染出来是空串 ⇒ 报错。
	o = base
	o.proxyIdentity = "{email}"
	if err := o.validate(); err == nil {
		t.Error("身份模板用了 {email} 却没给 -email 应该报错")
	}
}
