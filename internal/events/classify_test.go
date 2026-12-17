package events

import "testing"

func TestClassify(t *testing.T) {
	cases := []struct {
		name, method, ua, class, device string
	}{
		{"iphone safari", "GET", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0) Version/17.0 Mobile/15E148 Safari/604.1", "likely_human", "mobile"},
		{"windows chrome", "GET", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120.0 Safari/537.36", "likely_human", "desktop"},
		{"slack preview", "GET", "Slackbot-LinkExpanding 1.0 (+https://api.slack.com/robots)", "suspected_automation", "bot"},
		{"curl", "GET", "curl/8.4.0", "suspected_automation", "bot"},
		{"empty ua", "GET", "", "suspected_automation", "unknown"},
		{"head from browser", "HEAD", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Chrome/120", "head_request", "desktop"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Classify(tc.method, tc.ua)
			if got.Class != tc.class || got.Device != tc.device {
				t.Fatalf("Classify(%q,%q) = %+v; want class %s device %s", tc.method, tc.ua, got, tc.class, tc.device)
			}
		})
	}
}

func TestReferrerHostKeepsOnlyHost(t *testing.T) {
	cases := map[string]string{
		"": "",
		"https://Example.COM/private/path?token=secret": "example.com",
		"http://user:pw@intranet.local:8080/x":          "intranet.local:8080",
		"https://news.example/a#frag":                   "news.example",
	}
	for in, want := range cases {
		if got := ReferrerHost(in); got != want {
			t.Errorf("ReferrerHost(%q) = %q, want %q", in, got, want)
		}
	}
}
