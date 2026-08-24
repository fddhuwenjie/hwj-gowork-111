package httpx

import (
	"net/http"

	"gasstorage/internal/domain"
)

type startTestRequest struct {
	Version           int64   `json:"version"`
	StageNo           int     `json:"stage_no"`
	StageName         string  `json:"stage_name"`
	TargetPressureMPa float64 `json:"target_pressure_mpa"`
}

func (h *Handlers) startPlanTest(w http.ResponseWriter, r *http.Request) {
	planID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req startTestRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	t, err := h.svc.StartPlanTest(r.Context(), planID, req.Version, req.StageNo, req.StageName, req.TargetPressureMPa)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

type startRoundTestRequest struct {
	StageNo           int     `json:"stage_no"`
	StageName         string  `json:"stage_name"`
	TargetPressureMPa float64 `json:"target_pressure_mpa"`
}

func (h *Handlers) startRoundTest(w http.ResponseWriter, r *http.Request) {
	roundID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req startRoundTestRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	t, err := h.svc.StartRoundTest(r.Context(), roundID, req.StageNo, req.StageName, req.TargetPressureMPa)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (h *Handlers) getTest(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	t, err := h.svc.GetTest(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

type addReadingsRequest struct {
	Readings []domain.ReadingInput `json:"readings"`
}

func (h *Handlers) addReadings(w http.ResponseWriter, r *http.Request) {
	testID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req addReadingsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.svc.AddReadings(r.Context(), testID, req.Readings)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (h *Handlers) listReadings(w http.ResponseWriter, r *http.Request) {
	testID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items, next, err := h.svc.ListReadings(r.Context(), testID, cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items, next))
}

func (h *Handlers) sealTest(w http.ResponseWriter, r *http.Request) {
	testID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req versionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.svc.SealTest(r.Context(), testID, req.Version)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
