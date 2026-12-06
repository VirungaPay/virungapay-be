package tips

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"

	"virungapay-be/internal/audit"
	"virungapay-be/internal/crypto"
	"virungapay-be/internal/middleware"
	"virungapay-be/internal/money"
)

func (s *Service) ListPayees(ctx context.Context, role string) ([]Payee, error) {
	if !staff(role) {
		return nil, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	list, err := s.store.ListPayees(ctx)
	if err != nil {
		return nil, middleware.Internal("internal_error", "internal server error")
	}
	return list, nil
}

func (s *Service) CreatePayee(ctx context.Context, actorID, role string, req CreatePayeeRequest) (Payee, error) {
	if !staff(role) {
		return Payee{}, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	payee, ciphertext, nonce, err := s.buildPayee(req)
	if err != nil {
		return Payee{}, err
	}
	if err := s.store.InsertPayee(ctx, nil, payee, ciphertext, nonce); err != nil {
		return Payee{}, middleware.Internal("internal_error", "internal server error")
	}
	_ = s.audit.Write(ctx, nil, audit.Entry{
		ActorUserID: actorID, Action: "payee.create", EntityType: "payee", EntityID: payee.ID, After: publicPayeeAudit(payee),
	})
	return payee, nil
}

func (s *Service) UpdatePayee(ctx context.Context, actorID, role, id string, req UpdatePayeeRequest) (Payee, error) {
	if !staff(role) {
		return Payee{}, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	existing, ciphertext, nonce, err := s.store.PayeeByID(ctx, id)
	if errors.Is(err, errNotFound) {
		return Payee{}, middleware.NotFound("not_found", "payee was not found")
	}
	if err != nil {
		return Payee{}, middleware.Internal("internal_error", "internal server error")
	}
	before := publicPayeeAudit(existing)
	if req.DisplayName != "" {
		existing.DisplayName = strings.TrimSpace(req.DisplayName)
	}
	if req.Role != "" {
		if !validRoles[req.Role] {
			return Payee{}, middleware.Invalid("invalid_request", "choose a valid payee role")
		}
		existing.Role = req.Role
	}
	if req.Region != "" {
		existing.Region = strings.TrimSpace(req.Region)
	}
	if req.SupplierID != "" {
		existing.SupplierID = strings.TrimSpace(req.SupplierID)
	}
	if req.PhotoURL != "" {
		existing.PhotoURL = strings.TrimSpace(req.PhotoURL)
	}
	if req.Network != "" {
		network := strings.ToUpper(strings.TrimSpace(req.Network))
		if network != "MTN" && network != "AIRTEL" {
			return Payee{}, middleware.Invalid("invalid_request", "choose MTN or AIRTEL")
		}
		existing.Network = network
	}
	if req.MSISDN != "" {
		msisdn, ok := normalizeMSISDN(req.MSISDN)
		if !ok {
			return Payee{}, middleware.Invalid("invalid_request", "enter a Uganda mobile number")
		}
		ciphertext, nonce, err = s.cipher.Encrypt(msisdn)
		if err != nil {
			return Payee{}, middleware.Internal("internal_error", "internal server error")
		}
		existing.MSISDNLast4 = crypto.Last4(msisdn)
	}
	existing.UpdatedAt = s.now()
	if err := s.store.UpdatePayee(ctx, nil, existing, ciphertext, nonce); err != nil {
		if errors.Is(err, errNotFound) {
			return Payee{}, middleware.NotFound("not_found", "payee was not found")
		}
		return Payee{}, middleware.Internal("internal_error", "internal server error")
	}
	_ = s.audit.Write(ctx, nil, audit.Entry{
		ActorUserID: actorID, Action: "payee.update", EntityType: "payee", EntityID: existing.ID,
		Before: before, After: publicPayeeAudit(existing),
	})
	return existing, nil
}

func (s *Service) VerifyPayee(ctx context.Context, actorID, role, id string) (Payee, error) {
	return s.setPayeeStatus(ctx, actorID, role, id, PayeeVerified, "payee.verify")
}

func (s *Service) SuspendPayee(ctx context.Context, actorID, role, id string) (Payee, error) {
	return s.setPayeeStatus(ctx, actorID, role, id, PayeeSuspended, "payee.suspend")
}

func (s *Service) setPayeeStatus(ctx context.Context, actorID, role, id, status, action string) (Payee, error) {
	if !staff(role) {
		return Payee{}, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	existing, _, _, err := s.store.PayeeByID(ctx, id)
	if errors.Is(err, errNotFound) {
		return Payee{}, middleware.NotFound("not_found", "payee was not found")
	}
	if err != nil {
		return Payee{}, middleware.Internal("internal_error", "internal server error")
	}
	before := publicPayeeAudit(existing)
	at := s.now()
	if err := s.store.SetPayeeStatus(ctx, nil, id, status, at); err != nil {
		return Payee{}, middleware.Internal("internal_error", "internal server error")
	}
	existing.Status = status
	existing.UpdatedAt = at
	_ = s.audit.Write(ctx, nil, audit.Entry{
		ActorUserID: actorID, Action: action, EntityType: "payee", EntityID: id, Before: before, After: publicPayeeAudit(existing),
	})
	return existing, nil
}

func (s *Service) ImportPayeesCSV(ctx context.Context, actorID, role string, r io.Reader) (ImportReport, error) {
	if !staff(role) {
		return ImportReport{}, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	reader := csv.NewReader(r)
	reader.TrimLeadingSpace = true
	header, err := reader.Read()
	if err != nil {
		return ImportReport{}, middleware.Invalid("invalid_request", "CSV is empty")
	}
	idx := map[string]int{}
	for i, h := range header {
		idx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	required := []string{"display_name", "role", "network", "msisdn"}
	for _, key := range required {
		if _, ok := idx[key]; !ok {
			return ImportReport{}, middleware.Invalid("invalid_request", "CSV needs columns display_name, role, network, msisdn")
		}
	}
	report := ImportReport{}
	lineNo := 1
	for {
		lineNo++
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			report.Rejected++
			report.Errors = append(report.Errors, fmtLine(lineNo, "unreadable row"))
			continue
		}
		get := func(key string) string {
			i, ok := idx[key]
			if !ok || i >= len(row) {
				return ""
			}
			return strings.TrimSpace(row[i])
		}
		req := CreatePayeeRequest{
			DisplayName: get("display_name"),
			Role:        get("role"),
			Region:      get("region"),
			Network:     get("network"),
			MSISDN:      get("msisdn"),
			PhotoURL:    get("photo_url"),
			SupplierID:  get("supplier_id"),
		}
		payee, ciphertext, nonce, err := s.buildPayee(req)
		if err != nil {
			report.Rejected++
			report.Errors = append(report.Errors, fmtLine(lineNo, err.Error()))
			continue
		}
		if err := s.store.InsertPayee(ctx, nil, payee, ciphertext, nonce); err != nil {
			report.Rejected++
			report.Errors = append(report.Errors, fmtLine(lineNo, "could not save payee"))
			continue
		}
		_ = s.audit.Write(ctx, nil, audit.Entry{
			ActorUserID: actorID, Action: "payee.import", EntityType: "payee", EntityID: payee.ID, After: publicPayeeAudit(payee),
		})
		report.Accepted++
	}
	return report, nil
}

func (s *Service) WriteGuide(ctx context.Context, actorID, role string, req GuideWriteRequest) (GuideEntry, error) {
	if !staff(role) {
		return GuideEntry{}, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	kind := strings.TrimSpace(req.Kind)
	if kind != "tip" && kind != "service_price" {
		return GuideEntry{}, middleware.Invalid("invalid_request", "kind must be tip or service_price")
	}
	unit := strings.TrimSpace(req.Unit)
	switch unit {
	case "per_day", "per_trip", "per_item", "per_ride":
	default:
		return GuideEntry{}, middleware.Invalid("invalid_request", "choose a valid unit")
	}
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = "UGX"
	}
	if !money.Valid(currency) {
		return GuideEntry{}, middleware.Invalid("invalid_request", "unsupported currency")
	}
	min := req.MinMinor
	max := req.MaxMinor
	if min == 0 {
		min = req.SuggestedMinor
	}
	if max == 0 {
		max = req.SuggestedMinor
	}
	if req.SuggestedMinor < min || max < req.SuggestedMinor {
		return GuideEntry{}, middleware.Invalid("invalid_request", "check min/suggested/max amounts")
	}
	code := strings.TrimSpace(req.Code)
	region := strings.TrimSpace(req.Region)
	version, err := s.store.NextGuideVersion(ctx, code, region, kind)
	if err != nil {
		return GuideEntry{}, middleware.Internal("internal_error", "internal server error")
	}
	now := s.now()
	entry := GuideEntry{
		ID: uuid.NewString(), Kind: kind, Code: code, Label: strings.TrimSpace(req.Label),
		Region: region, Currency: currency, MinMinor: min, SuggestedMinor: req.SuggestedMinor,
		MaxMinor: max, Unit: unit, Notes: strings.TrimSpace(req.Notes), Source: strings.TrimSpace(req.Source),
		ReviewedAt: &now, Version: version, IsCurrent: true,
	}
	if err := s.store.InsertGuideVersion(ctx, nil, entry); err != nil {
		return GuideEntry{}, middleware.Internal("internal_error", "internal server error")
	}
	_ = s.audit.Write(ctx, nil, audit.Entry{
		ActorUserID: actorID, Action: "guide.upsert", EntityType: "price_guide_entry", EntityID: entry.ID, After: entry,
	})
	return entry, nil
}

func (s *Service) GetLimits(ctx context.Context, role string) (Limits, error) {
	if !staff(role) {
		return Limits{}, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	limits, err := s.store.Limits(ctx)
	if err != nil {
		return Limits{}, middleware.Internal("internal_error", "internal server error")
	}
	return limits, nil
}

func (s *Service) PutLimits(ctx context.Context, actorID, role string, limits Limits) (Limits, error) {
	if !staff(role) {
		return Limits{}, middleware.Forbidden("forbidden", "you cannot use this route")
	}
	if limits.MaxTipMinor <= 0 || limits.MaxDailyTipsMinor <= 0 || limits.FeeFlatMinor < 0 || limits.FeeBps < 0 {
		return Limits{}, middleware.Invalid("invalid_request", "check tip limit values")
	}
	currency := strings.ToUpper(strings.TrimSpace(limits.Currency))
	if currency == "" {
		currency = "UGX"
	}
	if !money.Valid(currency) {
		return Limits{}, middleware.Invalid("invalid_request", "unsupported currency")
	}
	limits.Currency = currency
	at := s.now()
	if err := s.store.SaveLimits(ctx, limits, at); err != nil {
		return Limits{}, middleware.Internal("internal_error", "internal server error")
	}
	limits.UpdatedAt = at
	_ = s.audit.Write(ctx, nil, audit.Entry{
		ActorUserID: actorID, Action: "tip_limits.update", EntityType: "tip_limits", EntityID: "1", After: limits,
	})
	return limits, nil
}

func (s *Service) buildPayee(req CreatePayeeRequest) (Payee, []byte, []byte, error) {
	role := strings.ToLower(strings.TrimSpace(req.Role))
	if !validRoles[role] {
		return Payee{}, nil, nil, middleware.Invalid("invalid_request", "choose a valid payee role")
	}
	network := strings.ToUpper(strings.TrimSpace(req.Network))
	if network != "MTN" && network != "AIRTEL" {
		return Payee{}, nil, nil, middleware.Invalid("invalid_request", "choose MTN or AIRTEL")
	}
	msisdn, ok := normalizeMSISDN(req.MSISDN)
	if !ok {
		return Payee{}, nil, nil, middleware.Invalid("invalid_request", "enter a Uganda mobile number")
	}
	name := strings.TrimSpace(req.DisplayName)
	if name == "" {
		return Payee{}, nil, nil, middleware.Invalid("invalid_request", "enter a display name")
	}
	ciphertext, nonce, err := s.cipher.Encrypt(msisdn)
	if err != nil {
		return Payee{}, nil, nil, middleware.Internal("internal_error", "internal server error")
	}
	token, err := randomToken()
	if err != nil {
		return Payee{}, nil, nil, middleware.Internal("internal_error", "internal server error")
	}
	at := s.now()
	return Payee{
		ID: uuid.NewString(), DisplayName: name, Role: role, SupplierID: strings.TrimSpace(req.SupplierID),
		Region: strings.TrimSpace(req.Region), Network: network, MSISDNLast4: crypto.Last4(msisdn),
		PhotoURL: strings.TrimSpace(req.PhotoURL), Status: PayeePending, QRToken: token,
		CreatedAt: at, UpdatedAt: at,
	}, ciphertext, nonce, nil
}

func normalizeMSISDN(phone string) (string, bool) {
	var digits strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	number := digits.String()
	switch {
	case strings.HasPrefix(number, "256") && len(number) == 12:
		number = number[3:]
	case strings.HasPrefix(number, "0") && len(number) == 10:
		number = number[1:]
	}
	if len(number) != 9 || number[0] != '7' {
		return "", false
	}
	return "+256" + number, true
}

func publicPayeeAudit(p Payee) map[string]any {
	return map[string]any{
		"id": p.ID, "display_name": p.DisplayName, "role": p.Role, "region": p.Region,
		"network": p.Network, "msisdn_last4": p.MSISDNLast4, "status": p.Status,
	}
}

func fmtLine(n int, msg string) string {
	return fmt.Sprintf("line %d: %s", n, msg)
}
