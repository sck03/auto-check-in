package provider

import (
	"context"
	"errors"
	"testing"
	"time"

	"auto-check-in/internal/domain"
	"auto-check-in/internal/port"
)

type uncertainCheckInSession struct {
	port.Session
	posts, reads       int
	confirmed          bool
	ambiguous          bool
	verificationBudget time.Duration
}

func (s *uncertainCheckInSession) Request(ctx context.Context, method, _ string, _ any) (port.Response, error) {
	if method == "POST" {
		s.posts++
		if s.ambiguous {
			return port.Response{Status: 200, Body: []byte(`<html>Unknown result</html>`)}, nil
		}
		return port.Response{}, port.ErrUncertain
	}
	s.reads++
	checked := "false"
	if s.posts > 0 {
		if deadline, ok := ctx.Deadline(); ok {
			s.verificationBudget = time.Until(deadline)
		}
		if s.confirmed {
			checked = "true"
		}
	}
	return port.Response{Status: 200, Body: []byte(`{"success":true,"data":{"stats":{"checked_in_today":` + checked + `}}}`)}, nil
}

func TestAPICheckInUncertaintyUsesBoundedReadsWithoutReplay(t *testing.T) {
	for _, adapter := range []string{"anyrouter", "newapi"} {
		for _, confirmed := range []bool{false, true} {
			for _, ambiguous := range []bool{false, true} {
				template, _ := domain.TemplateByID(adapter)
				session := &uncertainCheckInSession{confirmed: confirmed, ambiguous: ambiguous}
				result, err := DefaultRegistry()[adapter].CheckIn(context.Background(), session, template.Site, port.Response{})
				if session.posts != 1 || session.reads != 2 || session.verificationBudget <= 0 || session.verificationBudget > 5*time.Second {
					t.Fatalf("%s replayed a mutation or unbounded verification: %+v", adapter, session)
				}
				if confirmed {
					if err != nil || result.Status != domain.AlreadyDone || result.Evidence != "status_api" {
						t.Fatalf("confirmed result lost: %+v %v", result, err)
					}
				} else if ambiguous {
					if err != nil || result.Status != domain.Unverified {
						t.Fatalf("ambiguous result confirmed: %+v %v", result, err)
					}
				} else if !errors.Is(err, port.ErrUncertain) {
					t.Fatalf("uncertain result lost: %+v %v", result, err)
				}
			}
		}
	}
}

func TestAPICheckInRejectsInvalidPathBeforeNetwork(t *testing.T) {
	template, _ := domain.TemplateByID("anyrouter")
	for _, path := range []string{"", "//other.test/checkin", "https://other.test/checkin"} {
		site := template.Site
		site.CheckInPath = path
		session := &uncertainCheckInSession{}
		result, err := apiCheckIn(context.Background(), session, site, port.Response{})
		if err != nil || result.Status != domain.NeedsAttention || session.reads+session.posts != 0 {
			t.Fatalf("invalid path reached network: %q %+v %v", path, result, err)
		}
	}
}
