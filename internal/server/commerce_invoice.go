package server

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"sitecraft/internal/models"
	"sitecraft/ui/pages"

	"github.com/go-chi/chi/v5"
)

func nonEmptyOr(val, fallback string) string {
	if strings.TrimSpace(val) != "" {
		return strings.TrimSpace(val)
	}
	return fallback
}

var gostFieldReplacer = strings.NewReplacer("|", "", "\r", "", "\n", "")

func sanitizeGOSTField(s string) string {
	return strings.TrimSpace(gostFieldReplacer.Replace(s))
}

func buildGOSTPaymentCode(sup models.InvoiceEntity, purpose string, amount float64) string {
	kopecks := int64(math.Round(amount * 100))
	return fmt.Sprintf(
		"ST00012|Name=%s|PersonalAcc=%s|BankName=%s|BIC=%s|CorrespAcc=%s|PayeeINN=%s|KPP=%s|Purpose=%s|Sum=%d",
		sanitizeGOSTField(sup.Name),
		sanitizeGOSTField(sup.BankAccount),
		sanitizeGOSTField(sup.BankName),
		sanitizeGOSTField(sup.BankBIK),
		sanitizeGOSTField(sup.BankCorr),
		sanitizeGOSTField(sup.INN),
		sanitizeGOSTField(sup.KPP),
		sanitizeGOSTField(purpose),
		kopecks,
	)
}

func formatRublesInWords(amount float64) string {
	if amount < 0 {
		amount = 0
	}
	totalKop := int64(math.Round(amount * 100))
	rub := totalKop / 100
	kop := totalKop % 100
	return fmt.Sprintf("%d руб. %02d коп.", rub, kop)
}

// HandleInvoice renders a B2B invoice from real order and supplier settings data.
func (s *Server) HandleInvoice(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, _ := s.Repo.GetSiteSettings(ctx)
	content, _ := s.Repo.GetSiteContent(ctx)

	supplier := models.InvoiceEntity{
		Name:        nonEmptyOr(settings.LegalEntity, nonEmptyOr(settings.SiteName, "SiteCraft")),
		INN:         settings.INN,
		KPP:         settings.KPP,
		OGRN:        settings.OGRN,
		Address:     nonEmptyOr(settings.LegalAddress, content.Address),
		Phone:       nonEmptyOr(content.Phone1, content.Phone2),
		BankName:    settings.BankName,
		BankBIK:     settings.BankBIK,
		BankAccount: settings.BankAccount,
		BankCorr:    settings.BankCorr,
	}

	code := strings.TrimSpace(chi.URLParam(r, "code"))
	if code == "" {
		code = strings.TrimSpace(r.URL.Query().Get("code"))
	}

	inv := &models.InvoiceData{
		InvoiceDate: time.Now().Format("02.01.2006"),
		Supplier:    supplier,
		VATText:     "Без НДС (УСН)",
	}

	if code != "" {
		order, err := s.Queries.GetOrderByCode(ctx, code)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				http.NotFound(w, r)
				return
			}
			http.Error(w, "Failed to load invoice order", http.StatusInternalServerError)
			return
		}
		inv.OrderCode = order.OrderCode
		inv.InvoiceNumber = "СЧ-" + order.OrderCode
		custName := nonEmptyOr(order.ClientName, "Клиент")
		custPhone := order.ClientPhone
		notes := order.Notes
		if !s.isAdminRequest(r) {
			custName = maskPersonName(custName)
			custPhone = maskPhone(custPhone)
			notes = ""
		}
		inv.Customer = models.InvoiceEntity{
			Name:  custName,
			Phone: custPhone,
		}
		inv.Items = []models.InvoiceLineItem{
			{
				Index:    1,
				Title:    order.ItemTitle,
				Unit:     "усл.",
				Quantity: 1,
				Price:    order.TotalAmount,
				Amount:   order.TotalAmount,
			},
		}
		inv.TotalAmount = order.TotalAmount
		inv.Notes = notes
	} else {
		inv.InvoiceNumber = "СЧ-ПРЕВЬЮ"
		inv.Customer = models.InvoiceEntity{
			Name: "Образец плательщика",
		}
		services, _ := s.Repo.GetServices(ctx)
		var total float64
		for _, svc := range services {
			if len(inv.Items) >= 3 {
				break
			}
			p := parsePriceFloat(svc.Price)
			if p <= 0 {
				continue
			}
			idx := len(inv.Items) + 1
			inv.Items = append(inv.Items, models.InvoiceLineItem{
				Index:    idx,
				Title:    svc.Title,
				Unit:     "усл.",
				Quantity: 1,
				Price:    p,
				Amount:   p,
			})
			total += p
		}
		if len(inv.Items) == 0 {
			inv.Items = []models.InvoiceLineItem{
				{Index: 1, Title: "Консультационные услуги", Unit: "усл.", Quantity: 1, Price: 0, Amount: 0},
			}
		}
		inv.TotalAmount = total
	}

	inv.TotalInWords = formatRublesInWords(inv.TotalAmount)
	inv.PaymentCode = buildGOSTPaymentCode(supplier, "Оплата по счету "+inv.InvoiceNumber, inv.TotalAmount)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pages.InvoicePage(inv, settings).Render(ctx, w)
}
