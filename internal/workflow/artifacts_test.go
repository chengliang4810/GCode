package workflow

import "testing"

// 扩展名表是唯一的类型判据：表内给具体类型，表外给 octet-stream，不嗅探。
func TestContentTypeForPathUsesTheExtensionTable(t *testing.T) {
	cases := map[string]string{
		"report.md":           ContentTypeMarkdown,
		"report.MARKDOWN":     ContentTypeMarkdown,
		"data.json":           ContentTypeJSON,
		"notes.txt":           "text/plain",
		"chart.png":           "image/png",
		"book.pdf":            "application/pdf",
		"sheet.xlsx":          "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		"out/photo.JPEG":      "image/jpeg",
		"Makefile":            ContentTypeBinary,
		".gitignore":          ContentTypeBinary,
		"archive.tar.gz":      ContentTypeBinary,
		"report.v2 final":     ContentTypeBinary,
		"unknown.bin":         ContentTypeBinary,
		"no-extension-at-all": ContentTypeBinary,
	}
	for path, want := range cases {
		if got := ContentTypeForPath(path); got != want {
			t.Errorf("ContentTypeForPath(%q) = %q, want %q", path, got, want)
		}
	}
}

// 只有文本类才当字符串读；二进制必须保留字节。
func TestIsTextContentType(t *testing.T) {
	for _, mediaType := range []string{ContentTypeMarkdown, "text/plain", "text/csv", "text/html", ContentTypeJSON} {
		if !IsTextContentType(mediaType) {
			t.Errorf("%q should be readable as text", mediaType)
		}
	}
	for _, mediaType := range []string{"image/png", "application/pdf", ContentTypeBinary} {
		if IsTextContentType(mediaType) {
			t.Errorf("%q must keep its bytes", mediaType)
		}
	}
}
