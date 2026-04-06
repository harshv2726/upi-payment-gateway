package payment

import (
	"encoding/json"
	"net/http"
	"upi-gateway/internal/common"
)

// Handler handles payment HTTP requests.
type Handler struct {
	service *Service
}

// NewHandler creates a new payment handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// HandleP2P handles P2P transfer.
func (h *Handler) HandleP2P(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		common.JSONResponse(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}

	var req P2PRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		common.JSONResponse(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}

	tx, err := h.service.ProcessP2P(req)
	if err != nil {
		common.JSONResponse(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	if tx.Status == statusPending {
		common.JSONResponse(w, http.StatusAccepted, tx)
		return
	}
	common.JSONResponse(w, http.StatusOK, tx)
}

// HandleP2M handles P2M payment.
func (h *Handler) HandleP2M(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		common.JSONResponse(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}

	var req P2MRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		common.JSONResponse(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}

	tx, err := h.service.ProcessP2M(req)
	if err != nil {
		common.JSONResponse(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	if tx.Status == statusPending {
		common.JSONResponse(w, http.StatusAccepted, tx)
		return
	}
	common.JSONResponse(w, http.StatusOK, tx)
}

// HandleTransactionStatus handles status check.
func (h *Handler) HandleTransactionStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		common.JSONResponse(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}

	id := r.URL.Query().Get("id")
	if id == "" {
		common.JSONResponse(w, http.StatusBadRequest, map[string]string{"error": "missing id"})
		return
	}

	status, err := h.service.GetTransactionStatus(id)
	if err != nil {
		common.JSONResponse(w, http.StatusNotFound, map[string]string{"error": "transaction not found"})
		return
	}

	common.JSONResponse(w, http.StatusOK, status)
}

// HandleWebhooks handles webhook registration and delivery inspection.
func (h *Handler) HandleWebhooks(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		var req CreateWebhookRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			common.JSONResponse(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
			return
		}

		subscription, err := h.service.CreateWebhookSubscription(req)
		if err != nil {
			common.JSONResponse(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		common.JSONResponse(w, http.StatusCreated, subscription)
	case http.MethodGet:
		items, err := h.service.ListWebhookSubscriptions()
		if err != nil {
			common.JSONResponse(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		common.JSONResponse(w, http.StatusOK, map[string]interface{}{"items": items})
	default:
		common.JSONResponse(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

// HandleWebhookSimulation triggers simulated deliveries.
func (h *Handler) HandleWebhookSimulation(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		var req SimulateWebhookRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			common.JSONResponse(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
			return
		}

		deliveries, err := h.service.SimulateWebhookFanout(req)
		if err != nil {
			common.JSONResponse(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		common.JSONResponse(w, http.StatusOK, map[string]interface{}{"items": deliveries})
	case http.MethodGet:
		deliveries, err := h.service.ListWebhookDeliveries(r.URL.Query().Get("transaction_id"))
		if err != nil {
			common.JSONResponse(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		common.JSONResponse(w, http.StatusOK, map[string]interface{}{"items": deliveries})
	default:
		common.JSONResponse(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

// HandleSettlement handles settlement batch execution and history.
func (h *Handler) HandleSettlement(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		batch, transactions, err := h.service.RunSettlementBatch()
		if err != nil {
			common.JSONResponse(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		common.JSONResponse(w, http.StatusOK, map[string]interface{}{
			"batch":        batch,
			"transactions": transactions,
		})
	case http.MethodGet:
		items, err := h.service.ListSettlementBatches()
		if err != nil {
			common.JSONResponse(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		common.JSONResponse(w, http.StatusOK, map[string]interface{}{"items": items})
	default:
		common.JSONResponse(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}
