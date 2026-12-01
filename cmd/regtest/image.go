package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"gptrgtry/internal/auth"
	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/proxy"
)

// buildImageConfig 按模板 id 组出 imgapi 的配置。
//
// device-id 必须由调用方给(每号唯一):它是 25 字段 [14] 和 oai-device-id 头,
// 变了就等于换了一台设备在登这个号。
func buildImageConfig(fingerprintID, deviceID, accessToken, proxy string) (imgapi.Config, error) {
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
		Proxy:       proxy,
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
func resolveImageAccessToken(ctx context.Context, o options, proxyURL string) (string, error) {
	if o.imageToken != "" {
		return o.imageToken, nil
	}
	if o.refreshToken == "" {
		return "", fmt.Errorf("缺 access token:用 -image-token 或 -refresh-token")
	}

	client, err := auth.NewClient(auth.Config{
		Proxy:     proxyURL,
		UserAgent: auth.Chrome146UserAgent,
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
	// 服务端轮换 refresh_token:命令行那个旧值**这一刷新就作废了**,
	// 而新的只存在于这次响应里。不把它交出去,这个号之后就再也刷不了了
	// (巡检流程已经踩过这个坑:进程一挂,号就废了)。
	//
	// 交给 stdout —— 与 refreshTokens 的约定一致(token 走 stdout,
	// 进度与告警走 stderr),人自己重定向留档。
	if resp.RefreshToken != "" {
		fmt.Fprintf(os.Stderr, "notice: 服务端轮换了 refresh_token,命令行的旧值已失效;新的见 stdout\n")
		fmt.Printf("refresh_token: %s\n", resp.RefreshToken)
	}
	return resp.AccessToken, nil
}

// runImage 跑一次生图。
func runImage(ctx context.Context, o options) error {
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

	accessToken, err := resolveImageAccessToken(ctx, o, proxyURL)
	if err != nil {
		return err
	}
	cfg, err := buildImageConfig(o.fingerprintID, o.deviceID, accessToken, proxyURL)
	if err != nil {
		return err
	}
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
	if o.outDir != "" {
		// 输出目录先建出来:-out 给的通常是一个还不存在的目录,
		// 不建的话 os.WriteFile 会以「no such file or directory」失败,
		// 而图已经生成、额度已经花掉了 —— 报错会让人以为生图没成功。
		if err := os.MkdirAll(o.outDir, 0o700); err != nil {
			return fmt.Errorf("建输出目录 %s: %w", o.outDir, err)
		}
	}
	for i, img := range res.Images {
		if o.outDir == "" {
			fmt.Printf("图片 %d: %s (%s, %d bytes)\n", i+1, img.Filename, img.MIME, len(img.Data))
			continue
		}
		name := img.Filename
		if name == "" {
			name = fmt.Sprintf("image_%d.png", i+1)
		}
		path := filepath.Join(o.outDir, name)
		if err := os.WriteFile(path, img.Data, 0o600); err != nil {
			return fmt.Errorf("写 %s: %w", path, err)
		}
		fmt.Printf("%s\n", path)
	}
	return nil
}
