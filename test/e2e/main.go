package main

import (
	"encoding/json"
	"fmt"
	"net/smtp"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// MailData mirrors the server's MailData struct.
type MailData struct {
	Headers map[string]string `json:"headers"`
	HTML    string            `json:"html"`
	Text    string            `json:"text"`
}

// WSMessage mirrors server's WSMessage.
type WSMessage struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data,omitempty"`
	ID   string          `json:"id,omitempty"`
}

var (
	passed int
	failed int
)

func assert(name string, ok bool, detail string) {
	if ok {
		passed++
		fmt.Printf("  [PASS] %s\n", name)
	} else {
		failed++
		fmt.Printf("  [FAIL] %s — %s\n", name, detail)
	}
}

func main() {
	fmt.Println("========================================")
	fmt.Println("  Once Mail 端到端精确性测试")
	fmt.Println("========================================")

	fmt.Println()
	testCustomShortID()
	fmt.Println()
	testMailDeliveryAccuracy()
	fmt.Println()
	testMailContentIntegrity()
	fmt.Println()
	testHTMLMailRendering()
	fmt.Println()
	testNoMisdelivery()
	fmt.Println()
	testBlacklistBlocking()
	fmt.Println()
	testChineseSubject()

	fmt.Println()
	fmt.Println("========================================")
	fmt.Printf("  结果: %d 通过, %d 失败\n", passed, failed)
	fmt.Println("========================================")
	if failed > 0 {
		os.Exit(1)
	}
}

// connectWS creates a WebSocket connection and sets a custom shortID.
func connectWS(shortID string) (*websocket.Conn, error) {
	conn, _, err := websocket.DefaultDialer.Dial("ws://127.0.0.1:3000/ws", nil)
	if err != nil {
		return nil, fmt.Errorf("ws dial: %w", err)
	}
	// Set custom shortID
	msg := WSMessage{Type: "set_shortid", ID: shortID}
	if err := conn.WriteJSON(msg); err != nil {
		conn.Close()
		return nil, err
	}
	// Read back the shortid confirmation
	var resp WSMessage
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if err := conn.ReadJSON(&resp); err != nil {
		conn.Close()
		return nil, fmt.Errorf("no shortid response: %w", err)
	}
	if resp.Type != "shortid" || resp.ID != shortID {
		conn.Close()
		return nil, fmt.Errorf("unexpected response: %+v", resp)
	}
	return conn, nil
}

// readMail reads one mail from the WS connection with a timeout.
func readMail(conn *websocket.Conn, timeout time.Duration) (*MailData, error) {
	conn.SetReadDeadline(time.Now().Add(timeout))
	var raw WSMessage
	if err := conn.ReadJSON(&raw); err != nil {
		return nil, err
	}
	if raw.Type != "mail" {
		return nil, fmt.Errorf("expected type 'mail', got '%s'", raw.Type)
	}
	var mail MailData
	if err := json.Unmarshal(raw.Data, &mail); err != nil {
		return nil, fmt.Errorf("unmarshal mail: %w", err)
	}
	return &mail, nil
}

// sendSMTP sends an email via Go's net/smtp package.
func sendSMTP(from, to, subject, textBody, htmlBody string) error {
	c, err := smtp.Dial("127.0.0.1:25")
	if err != nil {
		return err
	}
	defer c.Close()

	if err := c.Hello("test"); err != nil {
		return err
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}

	// Build email headers + body
	var body strings.Builder
	body.WriteString(fmt.Sprintf("From: %s\r\n", from))
	body.WriteString(fmt.Sprintf("To: %s\r\n", to))
	body.WriteString(fmt.Sprintf("Subject: %s\r\n", subject))
	body.WriteString("Date: Tue, 31 Mar 2026 15:30:00 +0800\r\n")

	if htmlBody != "" {
		boundary := "----=_TestBoundary123"
		body.WriteString(fmt.Sprintf("Content-Type: multipart/alternative; boundary=\"%s\"\r\n", boundary))
		body.WriteString("MIME-Version: 1.0\r\n")
		body.WriteString("\r\n")
		// Text part
		body.WriteString(fmt.Sprintf("--%s\r\n", boundary))
		body.WriteString("Content-Type: text/plain; charset=utf-8\r\n\r\n")
		body.WriteString(textBody + "\r\n")
		// HTML part
		body.WriteString(fmt.Sprintf("--%s\r\n", boundary))
		body.WriteString("Content-Type: text/html; charset=utf-8\r\n\r\n")
		body.WriteString(htmlBody + "\r\n")
		body.WriteString(fmt.Sprintf("--%s--\r\n", boundary))
	} else {
		body.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
		body.WriteString("\r\n")
		body.WriteString(textBody + "\r\n")
	}

	if _, err := w.Write([]byte(body.String())); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// ========== Test 1: Custom ShortID ==========
func testCustomShortID() {
	fmt.Println("[Test 1] 自定义 ShortID 设置与确认")
	conn, err := connectWS("testuser001")
	if err != nil {
		assert("连接并设置 shortID", false, err.Error())
		return
	}
	defer conn.Close()
	assert("连接并设置 shortID 'testuser001'", true, "")
}

// ========== Test 2: Mail Delivery Accuracy ==========
func testMailDeliveryAccuracy() {
	fmt.Println("[Test 2] 邮件地址路由准确性 — 发给 user-a 的邮件只到 user-a")

	connA, err := connectWS("useraaaa")
	if err != nil {
		assert("连接 user-a", false, err.Error())
		return
	}
	defer connA.Close()

	connB, err := connectWS("userbbbb")
	if err != nil {
		assert("连接 user-b", false, err.Error())
		return
	}
	defer connB.Close()

	// Send mail to user-a only
	err = sendSMTP("sender@example.com", "useraaaa@localhost", "For User A Only", "Hello A", "")
	if err != nil {
		assert("发送邮件给 user-a", false, err.Error())
		return
	}
	assert("发送邮件给 user-a", true, "")

	// user-a should receive it
	time.Sleep(200 * time.Millisecond)
	mailA, err := readMail(connA, 5*time.Second)
	if err != nil {
		assert("user-a 收到邮件", false, err.Error())
		return
	}
	assert("user-a 收到邮件", true, "")
	assert("user-a 收到正确主题", mailA.Headers["subject"] == "For User A Only",
		fmt.Sprintf("got '%s'", mailA.Headers["subject"]))

	// user-b should NOT receive it (timeout expected)
	_, err = readMail(connB, 2*time.Second)
	assert("user-b 未收到该邮件 (无误投)", err != nil, "user-b unexpectedly received mail")
}

// ========== Test 3: Mail Content Integrity ==========
func testMailContentIntegrity() {
	fmt.Println("[Test 3] 纯文本邮件内容完整性验证")

	conn, err := connectWS("content01")
	if err != nil {
		assert("连接", false, err.Error())
		return
	}
	defer conn.Close()

	expectedFrom := "alice@example.com"
	expectedSubject := "测试邮件内容完整性"
	expectedText := "这是一封测试邮件，包含中文内容。\r\n第二行内容。"

	err = sendSMTP(expectedFrom, "content01@localhost", expectedSubject, expectedText, "")
	if err != nil {
		assert("发送纯文本邮件", false, err.Error())
		return
	}

	time.Sleep(200 * time.Millisecond)
	mail, err := readMail(conn, 5*time.Second)
	if err != nil {
		assert("收到邮件", false, err.Error())
		return
	}

	assert("发件人正确", strings.Contains(mail.Headers["from"], "alice@example.com"),
		fmt.Sprintf("got '%s'", mail.Headers["from"]))
	assert("主题正确", mail.Headers["subject"] == expectedSubject,
		fmt.Sprintf("got '%s'", mail.Headers["subject"]))
	assert("日期非空", mail.Headers["date"] != "", "date is empty")
	assert("纯文本内容包含中文", strings.Contains(mail.Text, "中文内容"),
		fmt.Sprintf("got '%s'", mail.Text))
}

// ========== Test 4: HTML Mail Rendering ==========
func testHTMLMailRendering() {
	fmt.Println("[Test 4] HTML 邮件内容 — 前端渲染准确性")

	conn, err := connectWS("htmltest1")
	if err != nil {
		assert("连接", false, err.Error())
		return
	}
	defer conn.Close()

	htmlContent := `<h1>欢迎使用 Once Mail</h1><p style="color:red;">这是<b>HTML</b>邮件</p><a href="https://example.com">链接</a>`
	textContent := "欢迎使用 Once Mail - 纯文本回退"

	err = sendSMTP("html-sender@test.com", "htmltest1@localhost", "HTML 邮件测试", textContent, htmlContent)
	if err != nil {
		assert("发送 HTML 邮件", false, err.Error())
		return
	}

	time.Sleep(200 * time.Millisecond)
	mail, err := readMail(conn, 5*time.Second)
	if err != nil {
		assert("收到 HTML 邮件", false, err.Error())
		return
	}

	// Verify HTML content is preserved
	assert("HTML 包含 <h1> 标签", strings.Contains(mail.HTML, "<h1>"),
		fmt.Sprintf("HTML: '%s'", mail.HTML))
	assert("HTML 包含 <b>HTML</b>", strings.Contains(mail.HTML, "<b>HTML</b>"),
		fmt.Sprintf("HTML: '%s'", mail.HTML))
	assert("HTML 包含 style 属性", strings.Contains(mail.HTML, `color:red`),
		fmt.Sprintf("HTML: '%s'", mail.HTML))
	assert("HTML 包含链接", strings.Contains(mail.HTML, `href="https://example.com"`),
		fmt.Sprintf("HTML: '%s'", mail.HTML))
	// Text part should also be present
	assert("Text 回退内容存在", strings.Contains(mail.Text, "纯文本回退"),
		fmt.Sprintf("Text: '%s'", mail.Text))

	// Verify frontend would render HTML (mail.html is truthy, so app.js uses .html())
	assert("前端将使用 HTML 渲染 (html 字段非空)", mail.HTML != "", "html is empty")
}

// ========== Test 5: No Misdelivery ==========
func testNoMisdelivery() {
	fmt.Println("[Test 5] 多用户并发 — 10 个用户各收各的邮件")

	const userCount = 10
	conns := make([]*websocket.Conn, userCount)
	received := make([]string, userCount)
	var mu sync.Mutex

	// Connect all users
	for i := 0; i < userCount; i++ {
		id := fmt.Sprintf("multiusr%02d", i)
		c, err := connectWS(id)
		if err != nil {
			assert(fmt.Sprintf("连接 %s", id), false, err.Error())
			return
		}
		conns[i] = c
		defer c.Close()
	}
	assert("10 个用户全部连接成功", true, "")

	// Send one mail to each user with unique subject
	for i := 0; i < userCount; i++ {
		to := fmt.Sprintf("multiusr%02d@localhost", i)
		subj := fmt.Sprintf("Mail-For-User-%02d", i)
		if err := sendSMTP("multi@test.com", to, subj, "body", ""); err != nil {
			assert(fmt.Sprintf("发送给 user %d", i), false, err.Error())
			return
		}
	}
	time.Sleep(500 * time.Millisecond)

	// Read from each connection
	var wg sync.WaitGroup
	for i := 0; i < userCount; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			m, err := readMail(conns[idx], 5*time.Second)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				received[idx] = "ERROR:" + err.Error()
			} else {
				received[idx] = m.Headers["subject"]
			}
		}(i)
	}
	wg.Wait()

	// Verify each user got exactly their own mail
	allCorrect := true
	for i := 0; i < userCount; i++ {
		expected := fmt.Sprintf("Mail-For-User-%02d", i)
		if received[i] != expected {
			assert(fmt.Sprintf("user %02d 收到正确邮件", i), false,
				fmt.Sprintf("expected '%s', got '%s'", expected, received[i]))
			allCorrect = false
		}
	}
	if allCorrect {
		assert("10 个用户全部收到且仅收到自己的邮件", true, "")
	}
}

// ========== Test 6: Blacklist Blocking ==========
func testBlacklistBlocking() {
	fmt.Println("[Test 6] 黑名单关键词拦截")

	conn, _, err := websocket.DefaultDialer.Dial("ws://127.0.0.1:3000/ws", nil)
	if err != nil {
		assert("连接 WebSocket", false, err.Error())
		return
	}
	defer conn.Close()

	// Try to set a blacklisted shortID
	conn.WriteJSON(WSMessage{Type: "set_shortid", ID: "admin"})

	// Server should NOT echo back a shortid for blacklisted ID
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var resp WSMessage
	err = conn.ReadJSON(&resp)
	if err != nil {
		// Timeout = good, server silently rejected
		assert("黑名单 'admin' 被拒绝 (无响应)", true, "")
	} else {
		if resp.Type == "shortid" && resp.ID == "admin" {
			assert("黑名单 'admin' 被拒绝", false, "server accepted blacklisted ID 'admin'")
		} else {
			assert("黑名单 'admin' 被拒绝 (非法响应)", true, "")
		}
	}
}

// ========== Test 7: Chinese Subject & Special Characters ==========
func testChineseSubject() {
	fmt.Println("[Test 7] 中文主题 & 特殊字符传递")

	conn, err := connectWS("cntest01")
	if err != nil {
		assert("连接", false, err.Error())
		return
	}
	defer conn.Close()

	subject := "你好世界 — 「特殊字符」<>&'\""
	err = sendSMTP("cn@test.com", "cntest01@localhost", subject, "内容", "")
	if err != nil {
		assert("发送中文主题邮件", false, err.Error())
		return
	}

	time.Sleep(200 * time.Millisecond)
	mail, err := readMail(conn, 5*time.Second)
	if err != nil {
		assert("收到邮件", false, err.Error())
		return
	}

	assert("中文主题完整保留", strings.Contains(mail.Headers["subject"], "你好世界"),
		fmt.Sprintf("got '%s'", mail.Headers["subject"]))
	assert("特殊字符保留", strings.Contains(mail.Headers["subject"], "「特殊字符」"),
		fmt.Sprintf("got '%s'", mail.Headers["subject"]))
}
