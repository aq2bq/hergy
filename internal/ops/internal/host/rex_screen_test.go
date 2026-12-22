package host

import (
	"encoding/json"
	"testing"
)

func TestRexScreenUsesByteOffsetsAndCaptureLineEnding(t *testing.T) {
	var methods []string
	screen, err := formatRex(func(method string, args, out any) error {
		methods = append(methods, method)
		input, ok := args.(map[string]any)
		if !ok || input["max_bytes"] != 960*1024 {
			t.Fatalf("arguments = %#v", args)
		}
		switch method {
		case "format":
			if input["format"] != "text" || input["trim"] != true || input["unwrap"] != true {
				t.Fatalf("format arguments = %#v", args)
			}
			return json.Unmarshal([]byte(`{"content":"あ","id":7}`), out)
		case "blob_read":
			if input["id"] != uint64(7) || input["offset"] != len("あ") {
				t.Fatalf("blob arguments = %#v", args)
			}
			return json.Unmarshal([]byte(`{"id":7,"data":"b","eof":true}`), out)
		default:
			t.Fatalf("unexpected method %q", method)
			return nil
		}
	}, func() bool { return true })
	if err != nil || screen != "あb\n" || len(methods) != 2 {
		t.Fatalf("screen=%q err=%v methods=%v", screen, err, methods)
	}
}
