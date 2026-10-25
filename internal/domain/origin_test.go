package domain

import "testing"

func TestCanonicalOriginMatchesBrowserDefaults(t *testing.T) {
	for input, want := range map[string]string{
		"https://EXAMPLE.com:443":                       "https://example.com",
		"http://EXAMPLE.com:80":                         "http://example.com",
		"https://example.com:8443":                      "https://example.com:8443",
		"https://[::1]:443":                             "https://[::1]",
		"http://[::1]:80":                               "http://[::1]",
		"https://例子.测试":                                 "https://xn--fsqu00a.xn--0zwm56d",
		"https://%E4%BE%8B%E5%AD%90.%E6%B5%8B%E8%AF%95": "https://xn--fsqu00a.xn--0zwm56d",
		"https://EXAMPLE.com:00443":                     "https://example.com",
		"https://example.com:08080":                     "https://example.com:8080",
		"https://example.com:":                          "https://example.com",
		"https://127.1":                                 "https://127.0.0.1",
		"https://0177.0.0.1":                            "https://127.0.0.1",
		"https://0x7f000001":                            "https://127.0.0.1",
		"https://2130706433.":                           "https://127.0.0.1",
		"https://[0:0:0:0:0:0:0:1]":                     "https://[::1]",
		"https://[::ffff:127.0.0.1]":                    "https://[::ffff:7f00:1]",
		"https://under_score.test":                      "https://under_score.test",
	} {
		t.Run(input, func(t *testing.T) {
			site := Templates()[2].Site
			site.BaseURL = input
			if err := site.Validate(true); err != nil || site.BaseURL != want {
				t.Fatalf("origin=%s want=%s err=%v", site.BaseURL, want, err)
			}
		})
	}
}

func TestSiteRejectsBrowserInvalidHostsAndPorts(t *testing.T) {
	for _, origin := range []string{
		"https://example.com:65536", "https://example.com:99999999999999999",
		"https://127.0.0.256", "https://4294967296", "https://0x100000000", "https://0xffffffffffffffffffff", "https://1.2.3.4.5", "https://09", "https://example.123",
		"https://[fe80::1%25eth0]", "https://[example.com]", "https://%25invalid.test", "https://example.com?",
	} {
		site := Templates()[2].Site
		site.BaseURL = origin
		if err := site.Validate(false); err == nil {
			t.Errorf("accepted an origin Chromium cannot use: %s", origin)
		}
	}
}

func TestCanonicalOriginNormalizesLegacyStorageWithoutChangingInvalidData(t *testing.T) {
	if got := CanonicalOrigin("https://例子.测试:00443/"); got != "https://xn--fsqu00a.xn--0zwm56d" {
		t.Fatal("legacy origin was not normalized", got)
	}
	for _, invalid := range []string{"https://site.test/path", "https://user:secret@site.test", "https://127.0.0.256", "opaque:session"} {
		if got := CanonicalOrigin(invalid); got != invalid {
			t.Fatal("invalid legacy key changed meaning", invalid, got)
		}
	}
}
