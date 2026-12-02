package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// manifestRecord 是落盘清单里的一行。
//
// ⚠️ **只放邮箱与设备 id** —— access_token / refresh_token 是凭据,
// **绝不落盘**(工具的既有立场:「本工具不把凭据写盘」)。
// 清单是「哪个账号用了哪个设备 id」的对照表,不是导入文件本身。
type manifestRecord struct {
	// Email 是账号邮箱 —— 清单靠它跟导入文件对上号。
	Email string `json:"email"`
	// DeviceID 是**注册那一次**真正用的设备 id。
	DeviceID string `json:"device_id"`
	// FingerprintID 是指纹模板 id;本卡不填(归 P2-9),omitempty 让它不出现。
	FingerprintID int `json:"fingerprint_id,omitempty"`
}

// appendManifest 往清单文件追加一行。
//
// ⚠️ **追加**而不是覆盖:一次注册写一行,批量注册跑 N 次就有 N 行。
// ⚠️ 权限 0600:里面有账号邮箱。
//
// ⚠️ **错误文本里不许带路径** —— 运营爱用账号名命名文件
// (alice@example.com.jsonl),路径进了错误文本就是凭据进了错误文本。
func appendManifest(path string, rec manifestRecord) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return manifestError("打不开清单文件", err)
	}
	defer f.Close()
	line, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("序列化清单记录: %w", err)
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		return manifestError("写不进清单文件", err)
	}
	return nil
}

// manifestError 造一条**不带路径**的错误。
//
// ⚠️ os 包的错误是 *fs.PathError —— 它**自带路径** ⇒ 直接 %w 包装
// 就会把路径(可能含邮箱)带进错误文本 ⇒ 这里只取里头的裸 errno。
func manifestError(msg string, err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return fmt.Errorf("%s: %w", msg, pe.Err)
	}
	return fmt.Errorf("%s: %w", msg, err)
}

// writeManifest 往清单里追加这个账号的设备 id。
//
// ⚠️ **清单写失败要不要让整个动作失败,分两种情况**:
//   - 注册**成功** ⇒ 失败就让动作失败(运营拿到「注册成功」的信号却没拿到设备 id,
//     下游导入就会用另一个设备 id ⇒ 与本卡要解决的问题一模一样);
//   - 「账号已建好但第二段失败」⇒ 只打 warning(这次动作**本来就**是失败的,
//     原来的错误更有价值,不能被清单错误盖掉)。
func writeManifest(o options, deviceID string) error {
	if o.manifestPath == "" {
		return nil
	}
	return appendManifest(o.manifestPath, manifestRecord{
		Email:    o.email,
		DeviceID: deviceID,
	})
}
