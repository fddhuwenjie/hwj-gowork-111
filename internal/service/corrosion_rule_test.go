package service

import (
	"testing"

	"gasstorage/internal/domain"
)

// TestCorrosionUsesLatestPublishedRule 连续发布两版完整性规则后，
// 新登记的腐蚀检测必须采用最新发布版本的壁厚损失阈值，而非旧版。
// 回归点：latestPublishedRule 曾用 PublishedAt.Before 取最早发布时间，
// 即最旧版本，导致结论与当前已发布规则相反。
func TestCorrosionUsesLatestPublishedRule(t *testing.T) {
	e := newTestEnv(t)
	site, err := e.svc.CreateSite(e.ctx, "S1", "库", "")
	e.must(err)
	grp, err := e.svc.CreateGroup(e.ctx, site.ID, "G1", "组")
	e.must(err)
	wb, err := e.svc.CreateWellbore(e.ctx, grp.ID, "W1", "井",
		domain.WellDual, domain.RiskMedium, 2500)
	e.must(err)

	// v1：壁厚损失阈值 40%。
	rv1, err := e.svc.CreateRule(e.ctx, "RV1", "规则v1", 30, 5, 2, 40, 2, 60)
	e.must(err)
	_, err = e.svc.PublishRule(e.ctx, rv1.ID, 1)
	e.must(err)

	// 仅 v1 时，损失 15% 在旧阈值下为 pass（15 < 40*0.7=28）。
	c1, err := e.svc.CreateCorrosion(e.ctx, wb.ID, 0, "ultrasonic", 15,
		e.clk.Now(), "RPT-1")
	e.must(err)
	if c1.Conclusion != domain.CorrosionPass {
		t.Fatalf("仅 v1 时 15%% 损失应为 pass，实际 %s", c1.Conclusion)
	}

	// 推进时间后再发布 v2：壁厚损失阈值收紧到 10%。
	e.clk.Advance(1e9) // 1s
	rv2, err := e.svc.CreateRule(e.ctx, "RV2", "规则v2", 30, 5, 2, 10, 2, 60)
	e.must(err)
	_, err = e.svc.PublishRule(e.ctx, rv2.ID, 1)
	e.must(err)

	// 当前最新已发布规则必须是 v2（阈值 10%）。
	latest, err := e.svc.latestPublishedRule(e.ctx, e.db)
	e.must(err)
	if latest == nil {
		t.Fatal("应存在已发布规则")
	}
	if latest.ID != rv2.ID {
		t.Fatalf("最新已发布规则应为 v2(id=%d)，实际 id=%d", rv2.ID, latest.ID)
	}

	// 新登记腐蚀检测：壁厚损失 15%。
	//   旧阈值 40% → pass（15 < 28）
	//   新阈值 10% → fail（15 >= 10）
	// 正确行为：采用最新 v2 → fail。
	c2, err := e.svc.CreateCorrosion(e.ctx, wb.ID, 0, "ultrasonic", 15,
		e.clk.Now(), "RPT-2")
	e.must(err)
	if c2.Conclusion != domain.CorrosionFail {
		t.Fatalf("连续发布两版后，新记录必须采用最新 v2 阈值给出 fail，实际 %s", c2.Conclusion)
	}
}

// TestLatestPublishedRuleSameTimestamp 验证发布时间相同时按 id 取最大，
// 保证连续发布（同秒发布）场景仍选中后发布者。
func TestLatestPublishedRuleSameTimestamp(t *testing.T) {
	e := newTestEnv(t)
	// 两版规则在同一假时钟时刻发布，published_at 相同。
	rv1, err := e.svc.CreateRule(e.ctx, "RV-A", "a", 30, 5, 2, 40, 2, 60)
	e.must(err)
	_, err = e.svc.PublishRule(e.ctx, rv1.ID, 1)
	e.must(err)
	rv2, err := e.svc.CreateRule(e.ctx, "RV-B", "b", 30, 5, 2, 10, 2, 60)
	e.must(err)
	_, err = e.svc.PublishRule(e.ctx, rv2.ID, 1)
	e.must(err)

	latest, err := e.svc.latestPublishedRule(e.ctx, e.db)
	e.must(err)
	if latest.ID != rv2.ID {
		t.Fatalf("同秒发布时应选中 id 较大的后发布者(id=%d)，实际 id=%d", rv2.ID, latest.ID)
	}
}
