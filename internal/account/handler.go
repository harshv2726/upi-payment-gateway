package account

import (
	"encoding/json"
	"net/http"
	"upi-gateway/internal/common"
)

// Handler handles account HTTP requests
type Handler struct {
	service *Service
}

// NewHandler creates a new account handler
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// HandleAccounts handles account-related requests
func (h *Handler) HandleAccounts(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		h.createAccount(w, r)
	case http.MethodGet:
		if r.URL.Query().Get("id") != "" {
			h.getAccount(w, r)
			return
		}
		h.listAccounts(w, r)
	case http.MethodPatch:
		h.adjustBalance(w, r)
	default:
		common.JSONResponse(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

// HandleVPAs handles VPA-related requests
func (h *Handler) HandleVPAs(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		h.createVPA(w, r)
	case http.MethodGet:
		switch {
		case r.URL.Query().Get("id") != "":
			h.getVPA(w, r)
		case r.URL.Query().Get("vpa") != "":
			h.resolveVPA(w, r)
		default:
			h.listVPAs(w, r)
		}
	default:
		common.JSONResponse(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (h *Handler) createAccount(w http.ResponseWriter, r *http.Request) {
	var req CreateAccountRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		common.JSONResponse(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}

	acc, err := h.service.CreateBankAccount(req)
	if err != nil {
		common.JSONResponse(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	common.JSONResponse(w, http.StatusCreated, acc)
}

func (h *Handler) getAccount(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		common.JSONResponse(w, http.StatusBadRequest, map[string]string{"error": "missing id"})
		return
	}

	acc, err := h.service.GetBankAccount(id)
	if err != nil {
		common.JSONResponse(w, http.StatusNotFound, map[string]string{"error": "account not found"})
		return
	}

	common.JSONResponse(w, http.StatusOK, acc)
}

func (h *Handler) listAccounts(w http.ResponseWriter, r *http.Request) {
	accounts, err := h.service.ListBankAccounts(r.URL.Query().Get("user_id"))
	if err != nil {
		common.JSONResponse(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	common.JSONResponse(w, http.StatusOK, map[string]interface{}{"items": accounts})
}

func (h *Handler) createVPA(w http.ResponseWriter, r *http.Request) {
	var req CreateVPARequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		common.JSONResponse(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}

	vpa, err := h.service.CreateVPA(req)
	if err != nil {
		common.JSONResponse(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	common.JSONResponse(w, http.StatusCreated, vpa)
}

func (h *Handler) getVPA(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		common.JSONResponse(w, http.StatusBadRequest, map[string]string{"error": "missing id"})
		return
	}

	vpa, err := h.service.GetVPA(id)
	if err != nil {
		common.JSONResponse(w, http.StatusNotFound, map[string]string{"error": "VPA not found"})
		return
	}

	common.JSONResponse(w, http.StatusOK, vpa)
}

func (h *Handler) resolveVPA(w http.ResponseWriter, r *http.Request) {
	vpa, err := h.service.ResolveVPA(r.URL.Query().Get("vpa"))
	if err != nil {
		common.JSONResponse(w, http.StatusNotFound, map[string]string{"error": "VPA not found"})
		return
	}

	common.JSONResponse(w, http.StatusOK, vpa)
}

func (h *Handler) listVPAs(w http.ResponseWriter, r *http.Request) {
	vpas, err := h.service.ListVPAs(r.URL.Query().Get("user_id"), r.URL.Query().Get("account_id"))
	if err != nil {
		common.JSONResponse(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	common.JSONResponse(w, http.StatusOK, map[string]interface{}{"items": vpas})
}

func (h *Handler) adjustBalance(w http.ResponseWriter, r *http.Request) {
	var req AdjustBalanceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		common.JSONResponse(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}

	account, err := h.service.AdjustBalance(req)
	if err != nil {
		common.JSONResponse(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	common.JSONResponse(w, http.StatusOK, account)
}
