package notifications

import (
	"context"
	"net"
	"strings"
	"testing"

	"sitecraft/internal/models"
)

func TestWebhookSSRFGuard(t *testing.T) {
	blocked := []string{
		"file:///etc/passwd",
		"ftp://example.com/hook",
		"http://127.0.0.1:8090/internal",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/admin",
		"http://172.16.0.1/admin",
		"http://192.168.1.1/admin",
		"http://[::1]:8080/hook",
		"http://[::ffff:127.0.0.1]/hook",
		"https:///no-host",
	}
	for _, raw := range blocked {
		if err := validateWebhookURL(raw); err == nil {
			t.Errorf("expected validateWebhookURL(%q) to fail, got nil", raw)
		}
	}

	if err := validateWebhookURL("https://crm.example.com/hook"); err != nil {
		t.Errorf("expected valid public HTTPS webhook URL to pass, got %v", err)
	}

	blockedIPs := []string{"127.0.0.1", "10.1.2.3", "172.16.5.4", "192.168.0.10", "169.254.169.254", "::1", "fc00::1", "fe80::1", "0.0.0.0"}
	for _, s := range blockedIPs {
		if !isBlockedWebhookIP(net.ParseIP(s)) {
			t.Errorf("expected IP %s to be blocked", s)
		}
	}
	if isBlockedWebhookIP(net.ParseIP("93.184.216.34")) {
		t.Errorf("expected public IP 93.184.216.34 to be allowed")
	}

	err := sendWebhook(context.Background(), "http://127.0.0.1:8090/secret", models.Lead{Name: "Test"})
	if err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("expected sendWebhook to reject loopback URL, got %v", err)
	}
}
