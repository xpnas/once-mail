package smtpd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"regexp"
	"strings"

	"github.com/emersion/go-message/mail"
	"github.com/emersion/go-smtp"

	"once-mail/internal/config"
	"once-mail/internal/hub"
)

var emailRegex = regexp.MustCompile(`(?i)[\w.+\-]+@[\w.+\-]+`)

const maxMailSize = 10 * 1024 * 1024

// Deliverer is the interface for delivering mail to WebSocket clients.
type Deliverer interface {
	DeliverMail(shortID string, mailJSON []byte)
}

type backend struct {
	deliverer Deliverer
}

func (b *backend) NewSession(c *smtp.Conn) (smtp.Session, error) {
	return &session{deliverer: b.deliverer}, nil
}

type session struct {
	deliverer Deliverer
	from      string
	to        []string
}

func (s *session) AuthPlain(username, password string) error {
	return nil
}

func (s *session) Mail(from string, opts *smtp.MailOptions) error {
	s.from = from
	return nil
}

func (s *session) Rcpt(to string, opts *smtp.RcptOptions) error {
	s.to = append(s.to, to)
	return nil
}

func (s *session) Data(r io.Reader) error {
	limited := io.LimitReader(r, maxMailSize)
	body, err := io.ReadAll(limited)
	if err != nil {
		return fmt.Errorf("failed to read mail body: %w", err)
	}

	mr, err := mail.CreateReader(bytes.NewReader(body))
	if err != nil {
		log.Printf("Failed to parse mail: %v", err)
		s.deliverBasic(body)
		return nil
	}
	defer mr.Close()

	header := mr.Header
	subject, _ := header.Subject()
	date, _ := header.Date()
	fromAddrs, _ := header.AddressList("From")
	toAddrs, _ := header.AddressList("To")

	fromStr := s.from
	if len(fromAddrs) > 0 {
		fromStr = fromAddrs[0].String()
	}
	toStr := ""
	if len(toAddrs) > 0 {
		toStr = toAddrs[0].Address
	} else if len(s.to) > 0 {
		toStr = s.to[0]
	}

	var htmlContent, textContent string
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			break
		}

		switch h := p.Header.(type) {
		case *mail.InlineHeader:
			ct, _, _ := h.ContentType()
			partBody, _ := io.ReadAll(p.Body)
			switch ct {
			case "text/html":
				htmlContent = string(partBody)
			case "text/plain":
				textContent = string(partBody)
			}
		}
	}

	mailData := &hub.MailData{
		Headers: map[string]string{
			"from":    fromStr,
			"to":      toStr,
			"subject": subject,
			"date":    date.Format("Mon, 02 Jan 2006 15:04:05 -0700"),
		},
		HTML: htmlContent,
		Text: textContent,
	}

	mailJSON, err := json.Marshal(mailData)
	if err != nil {
		log.Printf("Failed to marshal mail: %v", err)
		return nil
	}

	s.deliverToRecipients(toStr, mailJSON)
	return nil
}

func (s *session) deliverBasic(body []byte) {
	mailData := &hub.MailData{
		Headers: map[string]string{
			"from": s.from,
		},
		Text: string(body),
	}
	mailJSON, err := json.Marshal(mailData)
	if err != nil {
		return
	}
	for _, to := range s.to {
		s.deliverToRecipients(to, mailJSON)
	}
}

func (s *session) deliverToRecipients(toAddr string, mailJSON []byte) {
	targets := make([]string, len(s.to), len(s.to)+1)
	copy(targets, s.to)
	if toAddr != "" {
		targets = append(targets, toAddr)
	}

	delivered := make(map[string]struct{}, len(targets))
	for _, addr := range targets {
		addr = strings.ToLower(strings.TrimSpace(addr))
		match := emailRegex.FindString(addr)
		if match == "" {
			continue
		}
		atIdx := strings.IndexByte(match, '@')
		if atIdx < 0 {
			continue
		}
		shortID := match[:atIdx]
		if _, dup := delivered[shortID]; dup {
			continue
		}
		delivered[shortID] = struct{}{}
		s.deliverer.DeliverMail(shortID, mailJSON)
	}
}

func (s *session) Reset() {
	s.from = ""
	s.to = nil
}

func (s *session) Logout() error {
	return nil
}

// Start starts the SMTP server in a background goroutine.
func Start(cfg *config.Config, h Deliverer) error {
	be := &backend{deliverer: h}

	srv := smtp.NewServer(be)
	srv.Addr = fmt.Sprintf("%s:%d", cfg.SMTPHost, cfg.SMTPPort)
	srv.Domain = cfg.Domain
	srv.AllowInsecureAuth = true
	srv.MaxMessageBytes = maxMailSize
	srv.MaxRecipients = 50

	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return fmt.Errorf("SMTP listen error: %w", err)
	}

	log.Printf("SMTP server listening on %s", srv.Addr)
	go func() {
		if err := srv.Serve(ln); err != nil {
			log.Printf("SMTP server error: %v", err)
		}
	}()

	return nil
}
