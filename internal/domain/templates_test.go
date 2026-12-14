package domain

import "testing"

func TestTemplateCatalog(t *testing.T) {
	seen := map[string]bool{}
	for _, template := range Templates() {
		if seen[template.ID] || template.Site.Name == "" || template.Site.TemplateID != template.ID {
			t.Fatalf("invalid template identity: %+v", template)
		}
		seen[template.ID] = true
		site := template.Site
		if site.BaseURL == "" {
			site.BaseURL = "https://example.test"
		}
		if err := site.Validate(false); err != nil {
			t.Fatalf("%s defaults cannot be saved: %v", template.ID, err)
		}
	}
	if !seen["sub2api"] || !seen["arcane"] || seen["wong"] || seen["browser"] {
		t.Fatalf("unexpected templates: %v", seen)
	}
	copy := Templates()
	copy[0].Site.Name = "custom"
	copy[0].Site.Selectors.Username = "#custom"
	copy[0].Methods[0] = "custom"
	copy[0].Protocols[0].ID = "custom"
	original, _ := TemplateByID("anyrouter")
	if original.Site.Name != "AnyRouter" || original.Site.Selectors.Username == "#custom" || original.Methods[0] == "custom" || original.Protocols[0].ID == "custom" {
		t.Fatal("editing a template copy changed the catalog")
	}
}

func TestTemplateMustMatchCheckInMode(t *testing.T) {
	catalog := Templates()
	protocols := map[string]string{"unknown": "/checkin", "": "/checkin"}
	for _, template := range catalog {
		for _, p := range template.Protocols {
			protocols[p.ID] = p.Path
		}
	}
	protocols["browser"] = "/checkin"
	for _, template := range catalog {
		for adapter, path := range protocols {
			site := template.Site
			if site.BaseURL == "" {
				site.BaseURL = "https://example.test"
			}
			site.Adapter, site.Transport, site.CheckInPath = adapter, "browser", path
			site.Selectors.CheckIn, site.Selectors.Success = "#checkin", "#success"
			want := false
			for _, p := range template.Protocols {
				want = want || p.ID == adapter
			}
			if err := site.Validate(false); (err == nil) != want {
				t.Errorf("template=%s adapter=%s: %v", template.ID, adapter, err)
			}
		}
	}
	template, _ := TemplateByID("newapi")
	for _, id := range []string{"", "missing", "wong", "browser"} {
		site := template.Site
		site.BaseURL, site.TemplateID = "https://example.test", id
		if site.Validate(false) == nil {
			t.Fatalf("accepted unknown or removed template %q", id)
		}
		if (Credentials{Method: "cookie"}).Validate(site) == nil {
			t.Fatalf("accepted credentials for unknown template %q", id)
		}
	}
}

func TestPageCheckInAllowsAutomaticRecognitionWithBrowser(t *testing.T) {
	template, _ := TemplateByID("newapi")
	site := template.Site
	site.BaseURL, site.Adapter, site.CheckInPath = "https://example.test", "browser", "/daily"
	site.Selectors.CheckIn, site.Selectors.Success = "#checkin", "#success"
	if site.Validate(false) == nil {
		t.Fatal("page mode accepted HTTP transport")
	}
	site.Transport = "browser"
	if err := site.Validate(false); err != nil {
		t.Fatal(err)
	}
	site.Selectors.Success = ""
	site.Selectors.CheckIn = ""
	if err := site.Validate(false); err != nil {
		t.Fatal("automatic page recognition was rejected", err)
	}
}

func TestCheckInPathRequired(t *testing.T) {
	for _, id := range []string{"anyrouter", "newapi", "x666"} {
		template, _ := TemplateByID(id)
		site := template.Site
		site.BaseURL, site.CheckInPath = "https://example.test", ""
		if site.Validate(false) == nil {
			t.Fatalf("%s accepted missing path", id)
		}
	}
}
