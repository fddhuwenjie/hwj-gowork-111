package httpx

import (
	"net/http"
	"time"
)

type reviewPlanRequest struct {
	Version  int64  `json:"version"`
	Reviewer string `json:"reviewer"`
}

func (h *Handlers) reviewPlan(w http.ResponseWriter, r *http.Request) {
	planID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req reviewPlanRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	gaps, err := h.svc.ReviewPlan(r.Context(), planID, req.Version, req.Reviewer)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"gaps": gaps, "gap_count": len(gaps)})
}

type issuePermitRequest struct {
	Version   int64     `json:"version"`
	PermitNo  string    `json:"permit_no"`
	Reviewer  string    `json:"reviewer"`
	ValidFrom time.Time `json:"valid_from"`
	ValidTo   time.Time `json:"valid_to"`
}

func (h *Handlers) issuePermit(w http.ResponseWriter, r *http.Request) {
	planID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req issuePermitRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	permit, err := h.svc.IssuePermit(r.Context(), planID, req.Version, req.PermitNo,
		req.Reviewer, req.ValidFrom, req.ValidTo)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, permit)
}

func (h *Handlers) getPermit(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	p, err := h.svc.GetPermit(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *Handlers) listPermits(w http.ResponseWriter, r *http.Request) {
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
	items, next, err := h.svc.ListPermits(r.Context(), wellboreID, cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items, next))
}

type revokePermitRequest struct {
	Version  int64  `json:"version"`
	Operator string `json:"operator"`
}

func (h *Handlers) revokePermit(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req revokePermitRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	p, err := h.svc.RevokePermit(r.Context(), id, req.Version, req.Operator)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// preconditionGaps 注采前置条件缺口查询。
func (h *Handlers) preconditionGaps(w http.ResponseWriter, r *http.Request) {
	wellboreID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	gaps, err := h.svc.PreconditionGaps(r.Context(), wellboreID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"gaps": gaps, "gap_count": len(gaps)})
}

// evidenceGaps 完整性证据缺失查询。
func (h *Handlers) evidenceGaps(w http.ResponseWriter, r *http.Request) {
	wellboreID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	gaps, err := h.svc.EvidenceGaps(r.Context(), wellboreID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"gaps": gaps, "gap_count": len(gaps)})
}

// groupPressureTrend 井组压力趋势查询。
func (h *Handlers) groupPressureTrend(w http.ResponseWriter, r *http.Request) {
	groupID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	q := r.URL.Query()
	from, err := time.Parse(time.RFC3339, q.Get("from"))
	if err != nil {
		writeError(w, r, errInvalidTime("from", q.Get("from")))
		return
	}
	to, err := time.Parse(time.RFC3339, q.Get("to"))
	if err != nil {
		writeError(w, r, errInvalidTime("to", q.Get("to")))
		return
	}
	trend, err := h.svc.GroupPressureTrend(r.Context(), groupID, from, to)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"wellbores": trend})
}

func (h *Handlers) listJobs(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items, next, err := h.svc.ListJobs(r.Context(), cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items, next))
}
