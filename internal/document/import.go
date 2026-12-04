package document

import (
	"bytes"
	"encoding/json"
	"io"
	"unicode/utf8"
)

const MaxLegacyImportBytes = 10 * 1024 * 1024

func LegacyImport(raw []byte) (Document, error) {
	if len(raw) > MaxLegacyImportBytes {
		return Document{}, invalid("Story 导入文件不能超过 10 MB")
	}
	if !utf8.Valid(raw) {
		return Document{}, invalid("Story 导入文件不是有效的 UTF-8 JSON")
	}
	raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil || decoder.Decode(new(any)) != io.EOF {
		return Document{}, invalid("Story 导入文件不是有效的 UTF-8 JSON")
	}
	object, ok := value.(map[string]any)
	if !ok {
		return Document{}, invalid("导入文件必须包含一个 Story JSON 对象")
	}
	version := object["schemaVersion"]
	if version == "1.4" {
		return Document{}, invalid("Story 1.4 请使用主保存接口，不需要旧格式导入")
	}
	if version != nil && version != "1.0" && version != "1.1" && version != "1.2" && version != "1.3" {
		return Document{}, invalid("仅支持导入 Story 1.0–1.3 文件")
	}
	return Normalize(object)
}
