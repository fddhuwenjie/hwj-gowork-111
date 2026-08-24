package httpx

import (
	"net/http"
	"time"

	"gasstorage/internal/domain"
)

type submitPlanRequest struct {
	PlanNo            string    `json:"plan_no"`
	Kind              string    `json:"kind"`
	TargetPressureMPa float64   `json:"target_pressure_mpa"`
	PlannedStart      time.Time `json:"planned_start"`
	PlannedEnd        time.Time `json:"planned_end"`
	RuleVersionID     int64     `json:"rule_version_id"`
}

func (h *Handlers) submitPlan(w http.ResponseWriter, r *http.Request) {
	wellboreID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req submitPlanRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	plan, err := h.svc.SubmitPlan(r.Context(), wellboreID, req.PlanNo, domain.PlanKind(req.Kind),
		req.TargetPressureMPa, req.PlannedStart, req.PlannedEnd, req.RuleVersionID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, plan)
}

func (h *Handlers) getPlan(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	plan, err := h.svc.GetPlan(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (h *Handlers) listPlans(w http.ResponseWriter, r *http.Request) {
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
	items, next, err := h.svc.ListPlans(r.Context(), wellboreID, cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items, next))
}

func (h *Handlers) neighborCheck(w http.ResponseWriter, r *http.Request) {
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
	conflicts, err := h.svc.NeighborCheck(r.Context(), id, req.Version)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(conflicts, 0))
}

func (h *Handlers) planConflicts(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	conflicts, err := h.svc.GetPlanConflicts(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(conflicts, 0))
}

type applyIsolationRequest struct {
	Version     int64  `json:"version"`
	MeasureType string `json:"measure_type"`
	AppliedBy   string `json:"applied_by"`
}

func (h *Handlers) applyIsolation(w http.ResponseWriter, r *http.Request) {
	planID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req applyIsolationRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	iso, err := h.svc.ApplyIsolation(r.Context(), planID, req.Version, req.MeasureType, req.AppliedBy)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, iso)
}

type releaseIsolationRequest struct {
	Version    int64  `json:"version"`
	ReleasedBy string `json:"released_by"`
}

func (h *Handlers) releaseIsolation(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req releaseIsolationRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	iso, err := h.svc.ReleaseIsolation(r.Context(), id, req.Version, req.ReleasedBy)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, iso)
}
