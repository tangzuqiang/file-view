package main

import (
	"bytes"
	"context"
	"database/sql"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResolveChinesePathAndTraversal(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "中文目录")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "报告 2026.txt")
	if err := os.WriteFile(file, []byte("ok"), 0644); err != nil {
		t.Fatal(err)
	}
	s := &Server{root: root}
	got, err := s.resolve("中文目录/报告 2026.txt", false)
	if err != nil {
		t.Fatalf("中文路径解析失败: %v", err)
	}
	if got != file {
		t.Fatalf("得到 %q，期望 %q", got, file)
	}
	if _, err = s.resolve("../secret.txt", false); err == nil {
		t.Fatal("路径穿越未被拒绝")
	}
}

func TestRenameAndDeleteHandlers(t *testing.T) {
	root := t.TempDir()
	oldDir := filepath.Join(root, "旧目录")
	if err := os.Mkdir(oldDir, 0755); err != nil {
		t.Fatal(err)
	}
	s := &Server{root: root}
	body := []byte(`{"path":"旧目录","name":"新目录"}`)
	r := httptest.NewRequest("POST", "/api/rename", bytes.NewReader(body))
	w := httptest.NewRecorder()
	s.renameHandler(w, r)
	if w.Code != 200 {
		t.Fatalf("重命名失败 %d: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "新目录")); err != nil {
		t.Fatalf("新目录不存在: %v", err)
	}
	oldFile := filepath.Join(root, "旧文件.txt")
	if err := os.WriteFile(oldFile, []byte("ok"), 0644); err != nil {
		t.Fatal(err)
	}
	body = []byte(`{"path":"旧文件.txt","name":"新文件.txt"}`)
	r = httptest.NewRequest("POST", "/api/rename", bytes.NewReader(body))
	w = httptest.NewRecorder()
	s.renameHandler(w, r)
	if w.Code != 200 {
		t.Fatalf("文件重命名失败 %d: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "新文件.txt")); err != nil {
		t.Fatalf("新文件不存在: %v", err)
	}
	r = httptest.NewRequest("DELETE", "/api/delete?path="+url.QueryEscape("新目录"), nil)
	w = httptest.NewRecorder()
	s.deleteHandler(w, r)
	if w.Code != 200 {
		t.Fatalf("删除失败 %d: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "新目录")); !os.IsNotExist(err) {
		t.Fatal("目录未被删除")
	}
	r = httptest.NewRequest("DELETE", "/api/delete?path=", nil)
	w = httptest.NewRecorder()
	s.deleteHandler(w, r)
	if w.Code != 400 {
		t.Fatalf("删除根目录应返回 400，实际 %d", w.Code)
	}
}

func TestViewRouteKeepsDirectoryForRelativeAssets(t *testing.T) {
	root := t.TempDir()
	assetDir := filepath.Join(root, "中文页面", "assets")
	if err := os.MkdirAll(assetDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetDir, "图片.png"), []byte("png"), 0644); err != nil {
		t.Fatal(err)
	}
	s := &Server{root: root, previews: map[string]time.Time{"test-token": time.Now().Add(time.Minute)}}
	r := httptest.NewRequest("GET", "/view/test-token/%E4%B8%AD%E6%96%87%E9%A1%B5%E9%9D%A2/assets/%E5%9B%BE%E7%89%87.png", nil)
	w := httptest.NewRecorder()
	s.viewHandler(w, r)
	if w.Code != 200 {
		t.Fatalf("预览资源返回状态 %d: %s", w.Code, w.Body.String())
	}
	if w.Body.String() != "png" {
		t.Fatalf("预览资源内容错误: %q", w.Body.String())
	}
}

func TestChangePasswordRequiresMatchAndLogsOut(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "users.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err = initDatabase(db, Config{Username: "admin", Password: "admin-pass"}); err != nil {
		t.Fatal(err)
	}
	salt, hash, err := hashPassword("old-pass")
	if err != nil {
		t.Fatal(err)
	}
	res, err := db.Exec(`INSERT INTO users(username,password_salt,password_hash,is_admin,can_upload) VALUES(?,?,?,?,?)`, "alice", salt, hash, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	s := &Server{db: db, sessions: map[string]Session{
		"alice": {UserID: id, Expires: time.Now().Add(time.Hour)},
		"other": {UserID: id + 99, Expires: time.Now().Add(time.Hour)},
	}}

	post := func(user User, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/password", strings.NewReader(body))
		r = r.WithContext(context.WithValue(r.Context(), userContextKey, user))
		w := httptest.NewRecorder()
		s.passwordHandler(w, r)
		return w
	}
	alice := User{ID: id, Username: "alice"}

	w := post(alice, `{"current_password":"wrong","new_password":"new-pass","confirm_password":"new-pass"}`)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "当前密码不正确") {
		t.Fatalf("错误的当前密码应拒绝，实际 %d %s", w.Code, w.Body.String())
	}
	w = post(alice, `{"current_password":"old-pass","new_password":"new-pass","confirm_password":"other-pass"}`)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "两次输入的新密码不一致") {
		t.Fatalf("两次新密码不一致应拒绝，实际 %d %s", w.Code, w.Body.String())
	}
	if _, ok := s.sessions["alice"]; !ok {
		t.Fatal("失败的修改不应退出登录")
	}

	w = post(alice, `{"current_password":"old-pass","new_password":"new-pass","confirm_password":"new-pass"}`)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("修改密码失败 %d: %s", w.Code, w.Body.String())
	}
	var storedSalt, storedHash string
	if err = db.QueryRow(`SELECT password_salt,password_hash FROM users WHERE id=?`, id).Scan(&storedSalt, &storedHash); err != nil {
		t.Fatal(err)
	}
	if !verifyPassword("new-pass", storedSalt, storedHash) || verifyPassword("old-pass", storedSalt, storedHash) {
		t.Fatal("数据库中的密码未更新为新密码")
	}
	if _, ok := s.sessions["alice"]; ok {
		t.Fatal("修改成功后应清除该用户的登录会话")
	}
	if _, ok := s.sessions["other"]; !ok {
		t.Fatal("不应清除其他用户的会话")
	}
	foundLogout := false
	for _, c := range w.Result().Cookies() {
		if c.Name == "fileview_session" && c.MaxAge < 0 {
			foundLogout = true
		}
	}
	if !foundLogout {
		t.Fatal("修改成功后应清除登录 Cookie")
	}

	var adminID int64
	if err = db.QueryRow(`SELECT id FROM users WHERE username='admin'`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	w = post(User{ID: adminID, Username: "admin", IsAdmin: true}, `{"current_password":"admin-pass","new_password":"admin-new","confirm_password":"admin-new"}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("管理员应被拒绝，实际 %d %s", w.Code, w.Body.String())
	}
}

func TestEmbeddedJavaScriptIgnoresPlainTextMIME(t *testing.T) {
	original := mime.TypeByExtension(".js")
	if err := mime.AddExtensionType(".js", "text/plain"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if original != "" {
			_ = mime.AddExtensionType(".js", original)
		}
	})
	r := httptest.NewRequest(http.MethodGet, "/vue.global.prod.js", nil)
	w := httptest.NewRecorder()
	securityHeaders(embeddedAssetHandler()).ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("脚本状态 %d: %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" {
		t.Fatalf("Content-Type = %q，系统 MIME 为 text/plain 时浏览器会拒绝执行", got)
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("Vue")) {
		t.Fatal("响应内容不是 Vue 脚本")
	}
}
