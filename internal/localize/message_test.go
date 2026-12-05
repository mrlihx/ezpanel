package localize

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestGzipDictionariesMatchJSONSources(t *testing.T) {
	for _, tc := range []struct {
		file string
		got  map[string]string
	}{
		{"messages.zh.json", chineseMessages()},
		{"messages.en.json", englishMessages()},
	} {
		raw, err := os.ReadFile(tc.file)
		if err != nil {
			t.Fatalf("read %s: %v", tc.file, err)
		}
		var want map[string]string
		if err := json.Unmarshal(raw, &want); err != nil {
			t.Fatalf("unmarshal %s: %v", tc.file, err)
		}
		if !reflect.DeepEqual(tc.got, want) {
			t.Fatalf("%s.gz is out of sync with %s", tc.file, tc.file)
		}
	}
}
