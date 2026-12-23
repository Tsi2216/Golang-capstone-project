package notify

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/smtp"
	"time"
)

// Notifier delivers asynchronous order lifecycle notifications.
type Notifier interface {
	SendOrderEvent(ctx context.Context, event Notification) error
}

// Notification carries non-sensitive identifiers for an order event.
type Notification struct {
	OrderID   string
	UserID    string
	Status    string
	RequestID string
}

// LogNotifier is the default offline notifier when SMTP_HOST is unset.
type LogNotifier struct {
	logger *slog.Logger
}

// NewLogNotifier creates a LogNotifier writing structured records without PII.
func NewLogNotifier(logger *slog.Logger) *LogNotifier {
	return &LogNotifier{logger: logger}
}

// SendOrderEvent logs the notification delivery.
func (n *LogNotifier) SendOrderEvent(_ context.Context, ev Notification) error {
	n.logger.Info("notification dispatched",
		"channel", "log",
		"order_id", ev.OrderID,
		"user_id", ev.UserID,
		"status", ev.Status,
		"request_id", ev.RequestID,
	)
	return nil
}

// SMTPNotifier sends order notifications over SMTP (e.g. MailHog in local dev).
type SMTPNotifier struct {
	addr string
	from string
}

// NewSMTPNotifier configures an SMTPNotifier targeting host:port.
func NewSMTPNotifier(addr, from string) *SMTPNotifier {
	return &SMTPNotifier{addr: addr, from: from}
}

// SendOrderEvent attempts to deliver an email via SMTP, respecting context timeout.
func (n *SMTPNotifier) SendOrderEvent(ctx context.Context, ev Notification) error {
	d := net.Dialer{Timeout: 2 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", n.addr)
	if err != nil {
		return err
	}
	host, _, _ := net.SplitHostPort(n.addr)
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer c.Close()

	if err := c.Mail(n.from); err != nil {
		return err
	}
	if err := c.Rcpt("orders@addiseats.local"); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "Subject: Order %s (%s)\r\n\r\nOrder %s is now %s.\r\n", ev.OrderID, ev.Status, ev.OrderID, ev.Status)
	if err != nil {
		_ = w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
