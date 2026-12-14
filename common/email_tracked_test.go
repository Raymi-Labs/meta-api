package common

import (
	"errors"
	"fmt"
	"github.com/stretchr/testify/require"
	"net"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

func TestInvoiceEmailAttachmentTimeout(test *testing.T) {
	require.Equal(test, 31*time.Second, smtpAttachmentTimeout(1))
	require.Equal(test, 70*time.Second, smtpAttachmentTimeout(40*1024*1024))
	require.Equal(test, 90*time.Second, smtpAttachmentTimeout(100*1024*1024))
}

func TestQuotaNoticeSMTPOutcome(t *testing.T) {
	oldServer, oldPort, oldSSL, oldFrom := SMTPServer, SMTPPort, SMTPSSLEnabled, SMTPFrom
	t.Cleanup(func() { SMTPServer, SMTPPort, SMTPSSLEnabled, SMTPFrom = oldServer, oldPort, oldSSL, oldFrom })
	for _, outcome := range []string{"accepted", "rejected", "lost_reply", "attachment_ipv6"} {
		t.Run(outcome, func(t *testing.T) {
			SMTPServer = "127.0.0.1"
			if outcome == "attachment_ipv6" {
				SMTPServer = "::1"
			}
			listener, err := net.Listen("tcp", net.JoinHostPort(SMTPServer, "0"))
			if err != nil && outcome == "attachment_ipv6" {
				t.Skipf("IPv6 loopback unavailable: %v", err)
			}
			require.NoError(t, err)
			defer listener.Close()
			SMTPPort = listener.Addr().(*net.TCPAddr).Port
			SMTPSSLEnabled = false
			SMTPFrom = "sender@example.invalid"
			done := make(chan struct{})
			go func() {
				defer close(done)
				conn, e := listener.Accept()
				if e != nil {
					return
				}
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				tp := textproto.NewConn(conn)
				_ = tp.PrintfLine("220 fixture")
				for {
					line, e := tp.ReadLine()
					if e != nil {
						return
					}
					switch {
					case strings.HasPrefix(line, "EHLO"), strings.HasPrefix(line, "HELO"):
						_ = tp.PrintfLine("250 fixture")
					case strings.HasPrefix(line, "MAIL"), strings.HasPrefix(line, "RCPT"):
						_ = tp.PrintfLine("250 OK")
					case line == "DATA":
						_ = tp.PrintfLine("354 go")
						_, e = tp.ReadDotBytes()
						if e != nil {
							return
						}
						if outcome == "lost_reply" {
							return
						}
						if outcome == "rejected" {
							_ = tp.PrintfLine("550 rejected")
						} else {
							_ = tp.PrintfLine("250 queued")
						}
						return
					default:
						_ = tp.PrintfLine("500 unexpected")
					}
				}
			}()
			if outcome == "attachment_ipv6" {
				err = SendEmailTrackedWithAttachments("发票", "recipient@example.invalid", "fixture", []EmailAttachment{{Filename: "invoice.pdf", Data: []byte("%PDF-1.4")}})
			} else {
				err = SendEmailTrackedWithSenderName("公告", "recipient@example.invalid", "fixture", "Meta-API团队")
			}
			var unknown *SMTPOutcomeUnknown
			var rejected *textproto.Error
			switch outcome {
			case "accepted", "attachment_ipv6":
				require.NoError(t, err)
			case "rejected":
				require.True(t, errors.As(err, &rejected), fmt.Sprint(err))
				require.False(t, errors.As(err, &unknown))
			case "lost_reply":
				require.True(t, errors.As(err, &unknown), fmt.Sprint(err))
			}
			<-done
		})
	}
}
