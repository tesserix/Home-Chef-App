package handlers

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/homechef/api/models"
)

func TestDocketConsentAndStaleWorker(t *testing.T) {
	d := vendorDocket{State: "editing", Revision: 2}
	d.Plan.Currency = "INR"
	d.Plan.Items = []docketItem{{Name: "Dal", Price: 120, Size: "300 ml", Serves: 1}}
	if d.change("run", d.Plan) == nil {
		t.Fatal("started without a photo")
	}
	d.Plan.Items[0].Photos = []uuid.UUID{uuid.New()}
	if err := d.change("run", d.Plan); err != nil {
		t.Fatal(err)
	}
	old := d.Revision
	if d.change("pause", docketPlan{}) != nil || d.accept(old, "late result") {
		t.Fatal("pause must fence in-flight responses")
	}
	if d.change("run", d.Plan) != nil || !d.accept(d.Revision, "kitchen") || !d.accept(d.Revision, "dish") {
		t.Fatal("failed to resume")
	}
	if d.State != "ready" || d.Plan.Items[0].Description != "dish" || d.accept(d.Revision, "duplicate") {
		t.Fatal("duplicate delivery changed a finished plan")
	}
	if d.change("finish", docketPlan{}) != nil || d.change("run", d.Plan) == nil {
		t.Fatal("one-time completion must be terminal")
	}
}

func TestDocketRejectsInvalidScheduleAndGallery(t *testing.T) {
	item := docketItem{Name: "Dal", Price: 120, Size: "300 ml", Serves: 1}
	for _, mutate := range []func(*docketItem){
		func(i *docketItem) { i.Days = []int{7} },
		func(i *docketItem) { i.Days = []int{1, 1} },
		func(i *docketItem) { i.Dates = []string{"2027-02-29"} },
		func(i *docketItem) { i.Price = -1 },
		func(i *docketItem) { i.Photos = make([]uuid.UUID, 6) },
	} {
		bad := item
		mutate(&bad)
		if bad.valid() {
			t.Fatal("accepted invalid dish")
		}
	}
}

func TestDocketIgnoresForgedDraftAndGallery(t *testing.T) {
	d := vendorDocket{State: "editing"}
	p := docketPlan{Currency: "AUD", Step: 9, Description: "approved", Items: []docketItem{{
		Name: "Soup", Size: "Cup", Price: 8, Serves: 1, Submitted: true,
		Photos: []uuid.UUID{uuid.New()}, Description: "approved",
	}}}
	if d.change("save", p) != nil || d.Plan.Step != 0 || d.Plan.Description != "" ||
		d.Plan.Items[0].Submitted || len(d.Plan.Items[0].Photos) != 0 {
		t.Fatal("client controlled a protected field")
	}
	p.Currency = "INR"
	if d.change("save", p) == nil {
		t.Fatal("changed the units of previously saved prices")
	}
}

func TestDocketResumeRetainsCheckpoint(t *testing.T) {
	d := vendorDocket{State: "running", Revision: 3, Plan: docketPlan{
		Currency: "INR", Items: []docketItem{{Name: "Dal", Size: "Cup", Price: 120, Serves: 1, Photos: []uuid.UUID{uuid.New()}}},
	}}
	d.grant(draftScope, time.Minute)
	if !d.accept(3, "story") || d.change("pause", docketPlan{}) != nil ||
		d.change("run", d.Plan) != nil || d.Plan.Step != 1 {
		t.Fatal("resume lost the completed kitchen story")
	}
}

func TestDocketAuthorityIsScopedAndRevocable(t *testing.T) {
	d := vendorDocket{ID: uuid.New(), UserID: uuid.New(), State: "ready", Revision: 4}
	d.Plan.Items = []docketItem{{Name: "Dal", Price: 150}, {Name: "Soup", Price: 500}}
	if d.change("delegate", docketPlan{}) == nil {
		t.Fatal("cannot delegate an unlocked draft")
	}
	if d.change("finish", docketPlan{}) != nil || d.change("delegate", docketPlan{}) != nil {
		t.Fatal("owner could not delegate a reviewed plan")
	}
	if !d.authorized(menuScope, time.Now()) || d.authorized(draftScope, time.Now()) ||
		d.authorized(menuScope, time.Now().Add(8*24*time.Hour)) {
		t.Fatal("wrong scope or expired grant accepted")
	}
	if d.nextEligible(models.ChefProfile{PayoutCountry: "IN"}) != 0 {
		t.Fatal("expected first eligible dish")
	}
	d.Plan.Items[0].Submitted = true
	if d.nextEligible(models.ChefProfile{PayoutCountry: "IN"}) != -1 {
		t.Fatal("premium price requires personal acknowledgement")
	}
	old := d.Revision
	if d.change("revoke", docketPlan{}) != nil || d.Revision == old || d.authorized(menuScope, time.Now()) || d.State != "finished" {
		t.Fatal("revocation failed to fence pending work")
	}
}

func TestDocketDraftExpiresAndCannotSubmit(t *testing.T) {
	d := vendorDocket{State: "running"}
	d.grant(draftScope, time.Minute)
	if d.authorized(menuScope, time.Now()) || !d.authorized(draftScope, time.Now()) {
		t.Fatal("draft grant must never imply publication")
	}
	past := time.Now().Add(-time.Minute)
	d.ExpiresAt = &past
	if d.accept(d.Revision, "too late") {
		t.Fatal("expired inference committed")
	}
}
