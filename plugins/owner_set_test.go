package plugins

import "testing"

// Flag `.set` menerima satu atau dua strip: `--gc`, `-gc`, dan `gc` sama.
func TestParseSetRequestDashForms(t *testing.T) {
	cases := []struct {
		req   string
		mode  string
		group bool
		on    *bool
	}{
		{"self --gc", "self", true, nil},
		{"self -gc", "self", true, nil},
		{"self gc", "self", true, nil},
		{"self --gc on", "self", true, boolTrue()},
		{"self --gc off", "self", true, boolFalse()},
		{"public --gc", "public", true, nil},
		{"--gc off", "", true, boolFalse()},
		{"public", "public", false, nil},
	}
	for _, tc := range cases {
		got, ok := parseSetRequest(tc.req)
		if !ok {
			t.Fatalf("%q tidak ter-parse", tc.req)
		}
		if got.mode != tc.mode || got.group != tc.group {
			t.Fatalf("%q → mode=%q group=%v", tc.req, got.mode, got.group)
		}
		switch {
		case tc.on == nil && got.on != nil:
			t.Fatalf("%q: on harus nil", tc.req)
		case tc.on != nil && (got.on == nil || *got.on != *tc.on):
			t.Fatalf("%q: on tidak sesuai", tc.req)
		}
	}
}

func TestParseSetRequestRejectsUnknown(t *testing.T) {
	for _, req := range []string{"self foo", "public ponly", "self --gc maybe"} {
		if _, ok := parseSetRequest(req); ok {
			t.Fatalf("%q harusnya ditolak", req)
		}
	}
}

func TestSetUsageMentionsBothDashForms(t *testing.T) {
	usage := setUsage(&Ctx{Prefix: "."})
	if !contains(usage, "--gc") || !contains(usage, "public --gc") {
		t.Fatalf("usage tidak mengajarkan double-dash:\n%s", usage)
	}
}

func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) && (func() bool {
		for i := 0; i+len(needle) <= len(haystack); i++ {
			if haystack[i:i+len(needle)] == needle {
				return true
			}
		}
		return false
	})()
}

func boolTrue() *bool  { v := true; return &v }
func boolFalse() *bool { v := false; return &v }
