package software

import "testing"

func TestParseStubStatus(t *testing.T) {
	sample := `Active connections: 2 
server accepts handled requests
 252719 252719 35616 
Reading: 0 Writing: 2 Waiting: 0 
`
	st, err := parseStubStatus(sample)
	if err != nil {
		t.Fatalf("parseStubStatus failed: %v", err)
	}
	if st.ActiveConnections != 2 || st.Accepts != 252719 || st.Handled != 252719 || st.Requests != 35616 ||
		st.Reading != 0 || st.Writing != 2 || st.Waiting != 0 {
		t.Fatalf("unexpected stats: %+v", st)
	}
}

func TestNormalizeOpenRestyPerfValue(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
		ok   bool
	}{
		{"worker_processes", "auto", "auto", true},
		{"worker_processes", "4", "4", true},
		{"worker_processes", "0", "", false},
		{"worker_rlimit_nofile", "65535", "65535", true},
		{"worker_rlimit_nofile", "100", "", false},
		{"worker_connections", "51200", "51200", true},
		{"keepalive_timeout", "60", "60", true},
		{"server_tokens", "off", "off", true},
		{"server_tokens", "on", "on", true},
		{"server_tokens", "invalid", "", false},
		{"client_max_body_size", "50", "50m", true},
		{"client_max_body_size", "100m", "100m", true},
		{"server_names_hash_bucket_size", "512", "512", true},
		{"client_header_buffer_size", "32", "32k", true},
		{"client_body_buffer_size", "512", "512k", true},
		{"client_body_buffer_size", "", "", true},
	}
	for _, tc := range cases {
		got, ok := normalizeOpenRestyPerfValue(tc.name, tc.raw)
		if ok != tc.ok || (tc.ok && got != tc.want) {
			t.Errorf("normalizeOpenRestyPerfValue(%q, %q) = (%q, %v), want (%q, %v)", tc.name, tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}
