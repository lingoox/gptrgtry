package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gptrgtry/internal/auth"
	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/proxy"
)

// buildImageConfig 按模板 id 组出 imgapi 的配置。
//
// device-id 必须由调用方给(每号唯一):它是 25 字段 [14] 和 oai-device-id 头,
// 变了就等于换了一台设备在登这个号。
func buildImageConfig(fingerprintID, deviceID, accessToken, proxyURL string) (imgapi.Config, error) {
	id, err := strconv.Atoi(fingerprintID)
	if err != nil {
		return imgapi.Config{}, fmt.Errorf("fingerprint id %q 不是数字", fingerprintID)
	}
	tpl, ok := browserfp.TemplateByID(id)
	if !ok {
		return imgapi.Config{}, fmt.Errorf("指纹模板 id=%d 不存在", id)
	}
	if deviceID == "" {
		return imgapi.Config{}, fmt.Errorf("device-id 不能为空")
	}
	if accessToken == "" {
		return imgapi.Config{}, fmt.Errorf("access token 不能为空")
	}
	return imgapi.Config{
		AccessToken: accessToken,
		Proxy:       proxyURL,
		Fingerprint: *tpl,
		DeviceID:    deviceID,
	}, nil
}

// resolveImageAccessToken 拿到生图用的 access token。
//
// 优先用 -image-token;没有就用 -refresh-token 换 ——
// **不重新登录**:重新登录会吊销该账号其它会话的 token。
//
// proxyURL 由调用方传进来:换 token 与生图**必须是同一个出口**,
// 否则上游会看到两个出口 IP。
//
// ⚠️ 这一跳**没有取消能力**:auth.Client.Refresh 不吃 ctx,
// 底层 httpclient.Request 也不吃 —— 只能等它自己的超时。
// 所以这个函数没有 ctx 形参(别加一个假的)。
func resolveImageAccessToken(o options, proxyURL string) (string, error) {
	if o.imageToken != "" {
		return o.imageToken, nil
	}
	if o.refreshToken == "" {
		return "", fmt.Errorf("缺 access token:用 -image-token 或 -refresh-token")
	}

	client, err := auth.NewClient(auth.Config{
		Proxy:     proxyURL,
		UserAgent: auth.Chrome146UserAgent,
		BaseURL:   o.authBaseURL,
	})
	if err != nil {
		return "", fmt.Errorf("new client: %w", err)
	}
	resp, err := client.Refresh(o.refreshToken)
	if err != nil {
		return "", fmt.Errorf("refresh failed: %w", err)
	}
	if resp.AccessToken == "" {
		return "", fmt.Errorf("refresh 没返回 access_token")
	}
	// 服务端在 refresh 时**轮换** refresh_token:命令行那个旧值这一刷新就作废了,
	// 新的只存在于这次响应里 —— 不把它交出去,这个号之后就再也刷不了了。
	// (巡检流程已经踩过这个坑:进程一挂,号就废了。)
	if err := emitRefreshedTokens(o, resp); err != nil {
		return "", err
	}
	return resp.AccessToken, nil
}

// emitRefreshedTokens 把 refresh 轮换后的 token 交出去。
//
// 服务端在 refresh 时轮换 refresh_token,命令行那个旧值**这一刷新就作废**了,
// 新的只存在于这次响应里 —— 不把它交出去,这个号之后就再也刷不了了。
//
// 走 stdout(与 refreshTokens / watchAccount 一致):token 走 stdout,
// 进度与告警走 stderr。要留档请自己重定向 stdout。
//
// resp.RefreshToken 为空(服务端没轮换)时**什么都不打** ——
// 打一个空的 "refresh_token:" 会把人误导成「轮换了一个空 token」。
func emitRefreshedTokens(o options, resp *auth.RefreshResponse) error {
	if resp == nil || resp.RefreshToken == "" {
		return nil
	}
	return emitTokens(o, &resp.TokenResponse)
}

// writeImageFiles 把图片写到 outDir,返回写出的路径。
//
// ⚠️ 文件名**只取 base**:上游给的 file_name 是原样透传的
// (internal/imgapi/assets.go 不做任何净化),于是
// "../evil.png" 会写到 outDir 的上一层,
// "sub/evil.png" 会让 os.WriteFile 报「no such file or directory」——
// 而图已经生成、额度已经花掉了,报错却长得像「生图没成功」,
// 人会以为失败而重跑、再烧一次额度。
//
// 建目录要建到**最终路径的那一层**,不能只建 outDir。
func writeImageFiles(outDir string, imgs []imgapi.Image) ([]string, error) {
	if strings.TrimSpace(outDir) == "" {
		return nil, errors.New("输出目录不能为空")
	}
	var paths []string
	for i, img := range imgs {
		name := filepath.Base(strings.TrimSpace(img.Filename))
		// Base 之后还剩这几种「不是文件名」的值:空串、.、..
		// ⇒ 回退到兜底名(与「上游没给文件名」的处理一致)。
		if name == "" || name == "." || name == ".." {
			name = fmt.Sprintf("image_%d.png", i+1)
		}
		path := filepath.Join(outDir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("建输出目录 %s: %w", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, img.Data, 0o600); err != nil {
			return nil, fmt.Errorf("写 %s: %w", path, err)
		}
		paths = append(paths, path)
	}
	return paths, nil
}

// runImage 跑一次生图。
func runImage(ctx context.Context, o options) error {
	// -email 在 -image 下只有一个用途:派生粘性网关的身份。
	// 说清楚它,免得它看起来被忽略了(静默忽略是本项目反复吃亏的那一类)。
	if strings.TrimSpace(o.email) != "" {
		fmt.Fprintln(os.Stderr, "notice: -image 时 -email 只用于派生粘性网关的身份,不用于别的")
	}

	// 代理只解析一次 —— 换 token 和生图共用同一个出口。
	chosen, err := resolveProxy(ctx, o, false)
	if err != nil {
		return fmt.Errorf("resolve proxy: %w", err)
	}
	proxyURL := ""
	if chosen != nil {
		proxyURL = chosen.URL
		fmt.Fprintf(os.Stderr, "notice: using proxy %s\n", proxy.Redact(proxyURL))
		if chosen.ExitIP != "" {
			fmt.Fprintf(os.Stderr, "exit_ip=%s %s\n", chosen.ExitIP, chosen.Country)
		}
	}

	accessToken, err := resolveImageAccessToken(o, proxyURL)
	if err != nil {
		return err
	}
	cfg, err := buildImageConfig(o.fingerprintID, o.deviceID, accessToken, proxyURL)
	if err != nil {
		return err
	}
	// 测试注入点:生产路径留空 = 走 chatgpt.com 默认域名。
	cfg.BaseURL = o.imgBaseURL
	client, err := imgapi.New(cfg)
	if err != nil {
		return err
	}

	quota, err := client.Quota(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "notice: 额度查询失败(不影响生图): %v\n", err)
	} else {
		fmt.Fprintf(os.Stderr, "notice: 生图额度 remaining=%d reset_at=%s\n",
			quota.Remaining, quota.ResetAt.UTC().Format("2006-01-02T15:04:05Z"))
	}

	res, err := client.Generate(ctx, imgapi.GenerateOptions{Prompt: o.prompt})
	if err != nil {
		return fmt.Errorf("生图失败: %w", err)
	}
	fmt.Fprintf(os.Stderr, "notice: conversation=%s 图片数=%d\n", res.ConversationID, len(res.Images))
	// ⚠️ 上游出 0 张图必须**报错**:静默成功退出会让人以为图出来了
	// (「静默成功」正是本项目反复吃亏的那一类)。
	if len(res.Images) == 0 {
		return errors.New("上游没有返回任何图片")
	}

	if o.outDir == "" {
		for i, img := range res.Images {
			progress(o, "图片 %d: %s (%s, %d bytes)\n", i+1, img.Filename, img.MIME, len(img.Data))
		}
		return nil
	}
	paths, err := writeImageFiles(o.outDir, res.Images)
	if err != nil {
		return err
	}
	// 路径行走 progress:-json 时它自动进 stderr,stdout 只留 JSON。
	for _, path := range paths {
		progress(o, "%s\n", path)
	}
	return nil
}
