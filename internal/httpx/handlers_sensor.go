package httpx

import (
	"net/http"
	"time"

	"gasstorage/internal/domain"
)

type createSensorRequest struct {
	Code        string  `json:"code"`
	Position    string  `json:"position"`
	RangeMinMPa float64 `json:"range_min_mpa"`
	RangeMaxMPa float64 `json:"range_max_mpa"`
	AccuracyPct float64 `json:"accuracy_pct"`
}

func (h *Handlers) createSensor(w http.ResponseWriter, r *http.Request) {
	wellboreID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req createSensorRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	sn, err := h.svc.CreateSensor(r.Context(), wellboreID, req.Code, req.Position,
		req.RangeMinMPa, req.RangeMaxMPa, req.AccuracyPct)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, sn)
}

func (h *Handlers) getSensor(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	sn, err := h.svc.GetSensor(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sn)
}

func (h *Handlers) listSensors(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items, next, err := h.svc.ListSensors(r.Context(), cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items, next))
}

// calibrateRequest 校准请求：声明检测压力区间与时间区间，校准必须完整覆盖。
type calibrateRequest struct {
	Version              int64     `json:"version"`
	CalibratedAt         time.Time `json:"calibrated_at"`
	CalibrationValidDays int       `json:"calibration_valid_days"`
	CalibMinMPa          float64   `json:"calib_min_mpa"`
	CalibMaxMPa          float64   `json:"calib_max_mpa"`
	NeedMinMPa           float64   `json:"need_min_mpa"`
	NeedMaxMPa           float64   `json:"need_max_mpa"`
	IntervalStart        time.Time `json:"interval_start"`
	IntervalEnd          time.Time `json:"interval_end"`
}

func (h *Handlers) calibrateSensor(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req calibrateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	sn, err := h.svc.CalibrateSensor(r.Context(), id, req.Version,
		req.CalibratedAt, req.CalibrationValidDays, req.CalibMinMPa, req.CalibMaxMPa,
		req.NeedMinMPa, req.NeedMaxMPa, req.IntervalStart, req.IntervalEnd)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sn)
}

type createCorrosionRequest struct {
	RoundID        int64     `json:"round_id"`
	Method         string    `json:"method"`
	MaxWallLossPct float64   `json:"max_wall_loss_pct"`
	InspectedAt    time.Time `json:"inspected_at"`
	ReportNo       string    `json:"report_no"`
}

func (h *Handlers) createCorrosion(w http.ResponseWriter, r *http.Request) {
	wellboreID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req createCorrosionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	c, err := h.svc.CreateCorrosion(r.Context(), wellboreID, req.RoundID, req.Method,
		req.MaxWallLossPct, req.InspectedAt, req.ReportNo)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (h *Handlers) listCorrosions(w http.ResponseWriter, r *http.Request) {
	wellboreID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items, next, err := h.svc.ListCorrosions(r.Context(), wellboreID, cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items, next))
}

type createRuleRequest struct {
	Code               string  `json:"code"`
	Name               string  `json:"name"`
	MaxPressureMPa     float64 `json:"max_pressure_mpa"`
	MinPressureMPa     float64 `json:"min_pressure_mpa"`
	MaxStageDeviation  float64 `json:"max_stage_deviation_mpa"`
	MaxWallLossPct     float64 `json:"max_wall_loss_pct"`
	RequiredStages     int     `json:"required_stages"`
	ReadingIntervalSec int     `json:"reading_interval_sec"`
}

func (h *Handlers) createRule(w http.ResponseWriter, r *http.Request) {
	var req createRuleRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	rv, err := h.svc.CreateRule(r.Context(), req.Code, req.Name, req.MaxPressureMPa,
		req.MinPressureMPa, req.MaxStageDeviation, req.MaxWallLossPct,
		req.RequiredStages, req.ReadingIntervalSec)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, rv)
}

func (h *Handlers) publishRule(w http.ResponseWriter, r *http.Request) {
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
	rv, err := h.svc.PublishRule(r.Context(), id, req.Version)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rv)
}

func (h *Handlers) listRules(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items, next, err := h.svc.ListRules(r.Context(), cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items, next))
}

type openRoundRequest struct {
	Reason string `json:"reason"`
}

func (h *Handlers) openRound(w http.ResponseWriter, r *http.Request) {
	wellboreID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req openRoundRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	rd, err := h.svc.OpenRound(r.Context(), wellboreID, domain.RoundReason(req.Reason))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, rd)
}

func (h *Handlers) listRounds(w http.ResponseWriter, r *http.Request) {
	wellboreID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items, next, err := h.svc.ListRounds(r.Context(), wellboreID, cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items, next))
}
