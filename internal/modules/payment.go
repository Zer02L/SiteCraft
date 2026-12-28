package modules

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"sitecraft/internal/models"
	"sitecraft/internal/secrets"
)

var httpClient = &http.Client{
	Timeout: 10 * time.Second,
}

// PaymentProvider abstracts online payment systems (ЮKassa, Tinkoff, Stripe, Mock)
type PaymentProvider interface {
	CreatePayment(req models.PaymentRequest) (models.PaymentResponse, error)
	GetPaymentStatus(ctx context.Context, paymentID string) (models.PaymentStatus, error)
}

// YooKassaClient implements payments via ЮKassa REST API
type YooKassaClient struct {
	ShopID     string
	Secret     string
	Sandbox    bool
	BaseURL    string       // Optional override for testing (default: https://api.yookassa.ru/v3/payments)
	HTTPClient *http.Client // Optional HTTP client override for testing
}

// NewPaymentProvider creates a payment provider based on site settings
func NewPaymentProvider(settings models.SiteSettings) PaymentProvider {
	if !settings.EnablePayment || settings.PaymentShopID == "" || settings.PaymentSecret == "" {
		// Mock-провайдер для тестирования и песочницы без боевых ключей
		return &MockPaymentProvider{}
	}
	return &YooKassaClient{
		ShopID:   settings.PaymentShopID,
		Secret:   settings.PaymentSecret,
		Sandbox:  settings.PaymentSandbox,
	}
}

// CreatePayment creates a payment order in ЮKassa
func (y *YooKassaClient) CreatePayment(req models.PaymentRequest) (models.PaymentResponse, error) {
	currency := req.Currency
	if currency == "" {
		currency = "RUB"
	}

	payload := map[string]interface{}{
		"amount": map[string]interface{}{
			"value":    fmt.Sprintf("%.2f", req.Amount),
			"currency": currency,
		},
		"capture": true,
		"confirmation": map[string]interface{}{
			"type":       "redirect",
			"return_url": req.ReturnURL,
		},
		"description": req.Description,
	}
	if req.OrderCode != "" {
		payload["metadata"] = map[string]interface{}{
			"order_code": req.OrderCode,
		}
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return models.PaymentResponse{}, err
	}

	apiURL := y.BaseURL
	if apiURL == "" {
		apiURL = "https://api.yookassa.ru/v3/payments"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return models.PaymentResponse{}, err
	}

	httpReq.SetBasicAuth(y.ShopID, y.Secret)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Idempotence-Key", fmt.Sprintf("%d", time.Now().UnixNano()))

	client := y.HTTPClient
	if client == nil {
		client = httpClient
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return models.PaymentResponse{}, fmt.Errorf("yookassa request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return models.PaymentResponse{}, fmt.Errorf("yookassa error status %d: %s", resp.StatusCode, string(respBody))
	}

	var resData struct {
		ID           string `json:"id"`
		Status       string `json:"status"`
		Confirmation struct {
			ConfirmationURL string `json:"confirmation_url"`
		} `json:"confirmation"`
	}

	if err := json.Unmarshal(respBody, &resData); err != nil {
		return models.PaymentResponse{}, fmt.Errorf("failed to parse yookassa response: %w", err)
	}

	return models.PaymentResponse{
		PaymentID:  resData.ID,
		Status:     resData.Status,
		PaymentURL: resData.Confirmation.ConfirmationURL,
		IsMock:     false,
	}, nil
}

// GetPaymentStatus queries ЮKassa REST API for the authoritative status of a payment.
func (y *YooKassaClient) GetPaymentStatus(ctx context.Context, paymentID string) (models.PaymentStatus, error) {
	paymentID = strings.TrimSpace(paymentID)
	if paymentID == "" {
		return models.PaymentStatus{}, fmt.Errorf("payment id is required")
	}
	apiBase := strings.TrimRight(y.BaseURL, "/")
	if apiBase == "" {
		apiBase = "https://api.yookassa.ru/v3/payments"
	}
	apiURL := apiBase + "/" + url.PathEscape(paymentID)

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodGet, apiURL, nil)
	if err != nil {
		return models.PaymentStatus{}, err
	}
	httpReq.SetBasicAuth(y.ShopID, y.Secret)

	client := y.HTTPClient
	if client == nil {
		client = httpClient
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return models.PaymentStatus{}, fmt.Errorf("yookassa status request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return models.PaymentStatus{}, fmt.Errorf("yookassa status error %d: %s", resp.StatusCode, string(respBody))
	}

	var resData struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Paid   bool   `json:"paid"`
		Amount struct {
			Value    string `json:"value"`
			Currency string `json:"currency"`
		} `json:"amount"`
		Metadata struct {
			OrderCode string `json:"order_code"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(respBody, &resData); err != nil {
		return models.PaymentStatus{}, fmt.Errorf("failed to parse yookassa status response: %w", err)
	}

	amt, _ := strconv.ParseFloat(resData.Amount.Value, 64)
	return models.PaymentStatus{
		ID:        resData.ID,
		Status:    resData.Status,
		Paid:      resData.Paid,
		Amount:    amt,
		Currency:  resData.Amount.Currency,
		OrderCode: resData.Metadata.OrderCode,
	}, nil
}

const maxMockPayments = 512

var (
	mockPaymentsMu sync.Mutex
	mockPayments   = make(map[string]models.PaymentStatus)
)

// MockPaymentProvider handles test payments with signed, tracked payment IDs.
type MockPaymentProvider struct{}

func (m *MockPaymentProvider) CreatePayment(req models.PaymentRequest) (models.PaymentResponse, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return models.PaymentResponse{}, fmt.Errorf("generate mock payment nonce: %w", err)
	}
	nonce := hex.EncodeToString(raw[:])
	sig, err := secrets.SignToken("mock_payment", nonce)
	if err != nil {
		return models.PaymentResponse{}, fmt.Errorf("sign mock payment id: %w", err)
	}
	mockID := "mock_pay_" + nonce + "." + sig
	currency := req.Currency
	if currency == "" {
		currency = "RUB"
	}

	mockPaymentsMu.Lock()
	if len(mockPayments) >= maxMockPayments {
		clear(mockPayments)
	}
	mockPayments[mockID] = models.PaymentStatus{
		ID:        mockID,
		Status:    "succeeded",
		Paid:      true,
		Amount:    req.Amount,
		Currency:  currency,
		OrderCode: req.OrderCode,
	}
	mockPaymentsMu.Unlock()

	slog.Info("Created test payment", "id", mockID, "amount", req.Amount, "currency", currency)
	payURL := fmt.Sprintf("/payment/success?payment_id=%s&amount=%.2f", url.QueryEscape(mockID), req.Amount)
	if req.OrderCode != "" {
		payURL += "&order_code=" + url.QueryEscape(req.OrderCode)
	}
	return models.PaymentResponse{
		PaymentID:  mockID,
		Status:     "pending",
		PaymentURL: payURL,
		IsMock:     true,
	}, nil
}

func (m *MockPaymentProvider) GetPaymentStatus(_ context.Context, paymentID string) (models.PaymentStatus, error) {
	if !strings.HasPrefix(paymentID, "mock_pay_") {
		return models.PaymentStatus{}, fmt.Errorf("unknown mock payment id: %s", paymentID)
	}
	rest := strings.TrimPrefix(paymentID, "mock_pay_")
	nonce, sig, ok := strings.Cut(rest, ".")
	if !ok || nonce == "" || !secrets.VerifyToken("mock_payment", nonce, sig) {
		return models.PaymentStatus{}, fmt.Errorf("invalid mock payment signature")
	}

	mockPaymentsMu.Lock()
	status, found := mockPayments[paymentID]
	mockPaymentsMu.Unlock()
	if !found {
		return models.PaymentStatus{}, fmt.Errorf("unknown or expired mock payment id")
	}
	return status, nil
}
