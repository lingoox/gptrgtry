package main

import "testing"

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
	o := options{doImage: true, deviceID: "d", imageToken: "t"}
	if err := o.validate(); err != nil {
		t.Errorf("validate: %v", err)
	}
}

// -image 必须要 device-id:它进 25 字段 [14] 与 oai-device-id 头,
// 缺了就是「换了一台设备登这个号」。
func TestValidate_ImageNeedsDeviceID(t *testing.T) {
	o := options{doImage: true, imageToken: "t"}
	if err := o.validate(); err == nil {
		t.Error("只给 -image 不给 -device-id 应该报错")
	}
}

// -image 与 -watch 互斥:resolveAction 一看到 -image 就返回 actionImage,
// -watch 会被**静默忽略** —— 那正是本仓库踩过的坑(参数被忽略后跑去干别的事)。
func TestValidate_ImageAndWatchMutuallyExclusive(t *testing.T) {
	o := options{doImage: true, deviceID: "d", imageToken: "t", refreshToken: "rt", watchMinutes: 1}
	if err := o.validate(); err == nil {
		t.Error("-image 与 -watch 同时给应该报错")
	}
}

// -image 只做生图,不建号不登录。
func TestValidate_ImageAndLoginMutuallyExclusive(t *testing.T) {
	o := options{doImage: true, deviceID: "d", imageToken: "t", doLogin: true, email: "user@example.com"}
	if err := o.validate(); err == nil {
		t.Error("-image 与 -login 同时给应该报错")
	}
}
