package httpx

import (
	"net/http"
	"strconv"

	"gasstorage/internal/domain"
	"gasstorage/internal/service"
)

// Handlers 全部 HTTP 处理器。
type Handlers struct {
	svc *service.Service
}

// NewHandlers 创建处理器集合。
func NewHandlers(svc *service.Service) *Handlers { return &Handlers{svc: svc} }

// queryInt64 解析可选 int64 查询参数。
func queryInt64(r *http.Request, name string) (int64, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return 0, nil
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil || id < 0 {
		return 0, domain.InvalidArg("查询参数 %s 非法: %q", name, v)
	}
	return id, nil
}

type createSiteRequest struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Region string `json:"region"`
}

func (h *Handlers) createSite(w http.ResponseWriter, r *http.Request) {
	var req createSiteRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	site, err := h.svc.CreateSite(r.Context(), req.Code, req.Name, req.Region)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, site)
}

func (h *Handlers) getSite(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	site, err := h.svc.GetSite(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, site)
}

func (h *Handlers) listSites(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	items, next, err := h.svc.ListSites(r.Context(), cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items, next))
}

type updateSiteRequest struct {
	Name    string `json:"name"`
	Region  string `json:"region"`
	Version int64  `json:"version"`
}

func (h *Handlers) updateSite(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req updateSiteRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	site, err := h.svc.UpdateSite(r.Context(), id, req.Name, req.Region, req.Version)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, site)
}

type createGroupRequest struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

func (h *Handlers) createGroup(w http.ResponseWriter, r *http.Request) {
	siteID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req createGroupRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	g, err := h.svc.CreateGroup(r.Context(), siteID, req.Code, req.Name)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, g)
}

func (h *Handlers) getGroup(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	g, err := h.svc.GetGroup(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, g)
}

func (h *Handlers) listGroups(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	siteID, err := queryInt64(r, "site_id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	items, next, err := h.svc.ListGroups(r.Context(), siteID, cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items, next))
}

type createWellboreRequest struct {
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	WellType  string  `json:"well_type"`
	RiskLevel string  `json:"risk_level"`
	DepthM    float64 `json:"depth_m"`
}

func (h *Handlers) createWellbore(w http.ResponseWriter, r *http.Request) {
	groupID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req createWellboreRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	wb, err := h.svc.CreateWellbore(r.Context(), groupID, req.Code, req.Name,
		domain.WellType(req.WellType), domain.RiskLevel(req.RiskLevel), req.DepthM)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, wb)
}

func (h *Handlers) getWellbore(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	wb, err := h.svc.GetWellbore(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, wb)
}

func (h *Handlers) listWellbores(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageParams(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	groupID, err := queryInt64(r, "group_id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	items, next, err := h.svc.ListWellbores(r.Context(), groupID, cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items, next))
}

type createCasingRequest struct {
	LayerNo         int     `json:"layer_no"`
	LayerName       string  `json:"layer_name"`
	OuterDiameterMM float64 `json:"outer_diameter_mm"`
	WallThicknessMM float64 `json:"wall_thickness_mm"`
	TopDepthM       float64 `json:"top_depth_m"`
	BottomDepthM    float64 `json:"bottom_depth_m"`
	Material        string  `json:"material"`
}

func (h *Handlers) createCasing(w http.ResponseWriter, r *http.Request) {
	wellboreID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req createCasingRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	c, err := h.svc.AddCasing(r.Context(), wellboreID, req.LayerNo, req.LayerName,
		req.OuterDiameterMM, req.WallThicknessMM, req.TopDepthM, req.BottomDepthM, req.Material)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (h *Handlers) listCasings(w http.ResponseWriter, r *http.Request) {
	wellboreID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	items, err := h.svc.ListCasings(r.Context(), wellboreID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items, 0))
}

type versionRequest struct {
	Version int64 `json:"version"`
}

func (h *Handlers) completeStructure(w http.ResponseWriter, r *http.Request) {
	wellboreID, err := pathID(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req versionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	snap, err := h.svc.CompleteStructure(r.Context(), wellboreID, req.Version)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (h *Handlers) listSnapshots(w http.ResponseWriter, r *http.Request) {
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
	items, next, err := h.svc.ListSnapshots(r.Context(), wellboreID, cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items, next))
}
