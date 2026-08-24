package httpx

import (
	"net/http"
	"time"
)

func (h *Handlers) getAnomaly(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	a, err := h.svc.GetAnomaly(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (h *Handlers) listAnomalies(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	wellboreID, err := queryInt64(r, "wellbore_id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := r.URL.Query().Get("status")
	items, next, err := h.svc.ListAnomalies(r.Context(), wellboreID, status, cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items, next))
}

type locateAnomalyRequest struct {
	Version     int64  `json:"version"`
	Description string `json:"description"`
}

func (h *Handlers) locateAnomaly(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req locateAnomalyRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	a, err := h.svc.LocateAnomaly(r.Context(), id, req.Version, req.Description)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (h *Handlers) closeAnomaly(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req versionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	a, err := h.svc.CloseAnomaly(r.Context(), id, req.Version)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

type createRepairRequest struct {
	Version  int64     `json:"version"`
	Content  string    `json:"content"`
	Crew     string    `json:"crew"`
	Deadline time.Time `json:"deadline"`
}

func (h *Handlers) createRepair(w http.ResponseWriter, r *http.Request) {
	anomalyID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req createRepairRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	rp, err := h.svc.CreateRepair(r.Context(), anomalyID, req.Version, req.Content, req.Crew, req.Deadline)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, rp)
}

func (h *Handlers) getRepair(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	rp, err := h.svc.GetRepair(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rp)
}

func (h *Handlers) listRepairs(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	wellboreID, err := queryInt64(r, "wellbore_id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	items, next, err := h.svc.ListRepairs(r.Context(), wellboreID, cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items, next))
}

func (h *Handlers) finishRepair(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req versionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	rp, err := h.svc.FinishRepair(r.Context(), id, req.Version)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rp)
}

type closeRepairRequest struct {
	Version         int64   `json:"version"`
	RetestStageName string  `json:"retest_stage_name"`
	RetestTargetMPa float64 `json:"retest_target_mpa"`
}

func (h *Handlers) closeRepair(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req closeRepairRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.svc.CloseRepair(r.Context(), id, req.Version, req.RetestStageName, req.RetestTargetMPa)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
