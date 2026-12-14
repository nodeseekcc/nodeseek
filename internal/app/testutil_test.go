package app

import (
	"encoding/json"
	"io/fs"
	"os"
)

func decodeJSONString(s string, v any) error { return json.Unmarshal([]byte(s), v) }

func osDirFS(p string) fs.FS { return os.DirFS(p) }
