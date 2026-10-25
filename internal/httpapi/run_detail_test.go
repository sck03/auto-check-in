package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"auto-check-in/internal/domain"
)

func TestRunDetailSurvivesStatusFilterAndRequiresAuthentication(t *testing.T) {
	server, service := testAPI(t)
	ctx := context.Background()
	account, err := service.SaveAccount(ctx, "", domain.AccountInput{Name: "detail", SiteID: "anyrouter", Enabled: true, Schedule: domain.DefaultSchedule()})
	if err != nil {
		t.Fatal(err)
	}
	run, err := service.Repo.Enqueue(ctx, account.ID, "manual", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/runs/" + run.ID
	if status, _ := call(t, server, "GET", path, "", "", ""); status != http.StatusUnauthorized {
		t.Fatal("run detail bypassed authentication", status)
	}
	if status, _ := call(t, server, "GET", "/api/v1/runs/missing", "test-private-token", "", ""); status != http.StatusNotFound {
		t.Fatal("missing run did not return 404", status)
	}
	claimed, err := service.Repo.Claim(ctx, domain.ClaimOptions{AllowScheduled: true, Now: time.Now()})
	if err != nil || claimed == nil {
		t.Fatal(err)
	}
	settings, _ := service.Repo.Settings(ctx)
	if err := service.Repo.Finish(ctx, run.ID, domain.Result{Status: domain.Succeeded, Message: "confirmed"}, nil, settings, time.Now()); err != nil {
		t.Fatal(err)
	}
	status, body := call(t, server, "GET", "/api/v1/runs?status=running", "test-private-token", "", "")
	var list domain.RunPage
	if err := json.Unmarshal(body, &list); status != 200 || err != nil || list.Total != 0 {
		t.Fatal("terminal run remained in the running filter", status, err)
	}
	status, body = call(t, server, "GET", path, "test-private-token", "", "")
	var detail domain.Run
	if err := json.Unmarshal(body, &detail); status != 200 || err != nil || detail.Status != domain.Succeeded || detail.FinishedAt == nil {
		t.Fatalf("detail did not follow the terminal result: %d %+v %v", status, detail, err)
	}
}
