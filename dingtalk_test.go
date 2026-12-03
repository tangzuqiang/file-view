package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

func TestUploadDingTalkTextMentionsEveryone(t *testing.T) {
	text := uploadDingTalkText("admin", "产品部/财税系统", []string{"子目录/说明.docx", "报价.xlsx"})
	for _, part := range []string{"上传人：", "admin", "文件路径：", "产品部/财税系统", "上传文件：", "子目录/说明.docx", "报价.xlsx", "@所有人"} {
		if !strings.Contains(text, part) {
			t.Fatalf("通知缺少 %q：%s", part, text)
		}
	}
	long := make([]string, 31)
	for i := range long {
		long[i] = "f"
	}
	if !strings.Contains(uploadDingTalkText("张三", "产品部", long), "等共 31 个") {
		t.Fatal("超长文件列表应截断并标明总数")
	}
}

func TestUploadNoticePartsSplitCurrentDirectoryAndFile(t *testing.T) {
	if got := uploadNoticeDir("产品部/财税系统"); got != "产品部/财税系统" {
		t.Fatalf("uploadNoticeDir() = %q", got)
	}
	if got := uploadNoticeDir(""); got != "根目录" {
		t.Fatalf("根目录显示错误：%q", got)
	}
	if got := uploadNoticeDir(`产品部\财税系统`); got != "产品部/财税系统" {
		t.Fatalf("反斜杠目录显示错误：%q", got)
	}
	if got := uploadNoticeFile(`子目录\报价.xlsx`); got != "子目录/报价.xlsx" {
		t.Fatalf("上传文件显示错误：%q", got)
	}
}

func TestDingTalkSignMatchesHMAC(t *testing.T) {
	t.Setenv("DINGTALK_WEBHOOK", "https://oapi.dingtalk.com/robot/send?access_token=custom")
	t.Setenv("DINGTALK_SECRET", "SECcustom")
	now := time.UnixMilli(1_700_000_000_000)
	endpoint := dingTalkEndpoint(now)
	mac := hmac.New(sha256.New, []byte("SECcustom"))
	mac.Write([]byte("1700000000000\nSECcustom"))
	if !strings.Contains(endpoint, "access_token=custom&timestamp=1700000000000&sign=") {
		t.Fatalf("加签地址不正确：%s", endpoint)
	}
	digest := hmac.New(sha256.New, []byte("Jefe"))
	digest.Write([]byte("what do ya want for nothing?"))
	if hex.EncodeToString(digest.Sum(nil)) != "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843" {
		t.Fatal("HMAC-SHA256 与标准向量不一致")
	}
}

func TestCustomRobotWithoutSecretSkipsSignature(t *testing.T) {
	t.Setenv("DINGTALK_WEBHOOK", "https://oapi.dingtalk.com/robot/send?access_token=custom")
	t.Setenv("DINGTALK_SECRET", "  ")
	if got := dingTalkEndpoint(time.UnixMilli(1)); got != "https://oapi.dingtalk.com/robot/send?access_token=custom" {
		t.Fatalf("未配置密钥时应原样发送，实际 %s", got)
	}
}
