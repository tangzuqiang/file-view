package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// 与 auto-release-tool 使用同一个群机器人；可用环境变量覆盖。
const (
	defaultDingTalkWebhook = "https://oapi.dingtalk.com/robot/send?access_token=7b9b9626541c1fc5f27082e736d66fc0a560eb69612ea69a3083f8ebf6803a49"
	defaultDingTalkSecret  = "SEC7c1fdec91967353391f5ef2dcd6b4cd166f06c82d27480d16dcc391129c0e504"
)

func dingTalkEndpoint(now time.Time) string {
	custom := strings.TrimSpace(os.Getenv("DINGTALK_WEBHOOK"))
	webhook := defaultDingTalkWebhook
	secret := defaultDingTalkSecret
	if custom != "" {
		webhook = custom
		secret = strings.TrimSpace(os.Getenv("DINGTALK_SECRET"))
	} else if envSecret := strings.TrimSpace(os.Getenv("DINGTALK_SECRET")); envSecret != "" {
		secret = envSecret
	}
	if secret == "" {
		return webhook
	}
	timestamp := now.UnixMilli()
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(fmt.Sprintf("%d\n%s", timestamp, secret)))
	sign := url.QueryEscape(base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	joiner := "&"
	if !strings.Contains(webhook, "?") {
		joiner = "?"
	}
	return fmt.Sprintf("%s%stimestamp=%d&sign=%s", webhook, joiner, timestamp, sign)
}

func dingTalkLabel(name string) string {
	return "<font colorTokenV2=common_gray1_color>" + name + "</font>"
}

func uploadDingTalkText(uploader, filePath string, files []string) string {
	name := strings.TrimSpace(uploader)
	if name == "" {
		name = "未知用户"
	}
	filePath = strings.TrimSpace(filePath)
	if filePath == "" {
		filePath = "根目录"
	}
	shown := files
	suffix := ""
	const limit = 30
	if len(shown) > limit {
		suffix = fmt.Sprintf(" 等共 %d 个", len(files))
		shown = shown[:limit]
	}
	return strings.Join([]string{
		"**文件上传**",
		dingTalkLabel("上传人：") + " " + name,
		dingTalkLabel("文件路径：") + " " + filePath,
		dingTalkLabel("上传文件：") + " " + strings.Join(shown, "、") + suffix,
		"@所有人",
	}, "\n\n")
}

func sendUploadDingTalk(uploader, filePath string, files []string) error {
	if len(files) == 0 {
		return nil
	}
	text := uploadDingTalkText(uploader, filePath, files)
	payload, err := json.Marshal(map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]string{
			"title": "文件上传",
			"text":  text,
		},
		"at": map[string]any{"isAtAll": true},
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, dingTalkEndpoint(time.Now()), bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("钉钉推送请求失败：%w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("钉钉推送失败：HTTP %d", resp.StatusCode)
	}
	var result struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err = json.Unmarshal(body, &result); err != nil {
		return fmt.Errorf("钉钉推送响应无法解析：%s", bytes.TrimSpace(body))
	}
	if result.ErrCode != 0 {
		if result.ErrMsg == "" {
			result.ErrMsg = "未知错误"
		}
		return fmt.Errorf("钉钉推送失败：%s（%d）", result.ErrMsg, result.ErrCode)
	}
	return nil
}
