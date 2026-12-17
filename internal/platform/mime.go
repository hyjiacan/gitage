package platform

import (
	"path"
	"strings"

	"gitage/internal/model"
)

// MIMETable maps lowercase extension (with leading dot) to MIME type.
var MIMETable = map[string]string{
	".html":     "text/html; charset=utf-8",
	".htm":      "text/html; charset=utf-8",
	".css":      "text/css; charset=utf-8",
	".js":       "application/javascript; charset=utf-8",
	".mjs":      "application/javascript; charset=utf-8",
	".json":     "application/json; charset=utf-8",
	".xml":      "application/xml; charset=utf-8",
	".txt":      "text/plain; charset=utf-8",
	".text":     "text/plain; charset=utf-8",
	".md":       "text/markdown; charset=utf-8",
	".markdown": "text/markdown; charset=utf-8",
	".csv":      "text/csv; charset=utf-8",
	".sql":      "text/plain; charset=utf-8",
	".java":     "text/plain; charset=utf-8",
	".cs":       "text/plain; charset=utf-8",
	".cpp":      "text/plain; charset=utf-8",
	".mm":       "text/plain; charset=utf-8",
	".h":        "text/plain; charset=utf-8",
	".c":        "text/plain; charset=utf-8",
	".log":      "text/plain; charset=utf-8",
	".ts":       "text/plain; charset=utf-8",
	".py":       "text/plain; charset=utf-8",
	".go":       "text/plain; charset=utf-8",
	".sh":       "text/plain; charset=utf-8",
	".yaml":     "text/plain; charset=utf-8",
	".yml":      "text/plain; charset=utf-8",
	".toml":     "text/plain; charset=utf-8",
	".ini":      "text/plain; charset=utf-8",
	".conf":     "text/plain; charset=utf-8",
	".pdf":      "application/pdf",
	".png":      "image/png",
	".jpg":      "image/jpeg",
	".jpeg":     "image/jpeg",
	".gif":      "image/gif",
	".bmp":      "image/bmp",
	".webp":     "image/webp",
	".ico":      "image/x-icon",
	".svg":      "image/svg+xml",
	".mp3":      "audio/mpeg",
	".mp4":      "video/mp4",
	".webm":     "video/webm",
	".woff":     "font/woff",
	".woff2":    "font/woff2",
	".ttf":      "font/ttf",
	".otf":      "font/otf",
	".eot":      "application/vnd.ms-fontobject",
	".zip":      "application/zip",
	".gz":       "application/gzip",
	".tar":      "application/x-tar",
	".7z":       "application/x-7z-compressed",
	".doc":      "application/msword",
	".docx":     "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xls":      "application/vnd.ms-excel",
	".xlsx":     "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".ppt":      "application/vnd.ms-powerpoint",
	".pptx":     "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".vsd":      "application/vnd.visio",
	".vsdx":     "application/vnd.ms-visio.drawing",
	".xmind":    "application/x-xmind",
	".rtf":      "application/rtf",
	".odt":      "application/vnd.oasis.opendocument.text",
	".ods":      "application/vnd.oasis.opendocument.spreadsheet",
	".odp":      "application/vnd.oasis.opendocument.presentation",
	".wasm":     "application/wasm",
}

// ExtOf returns the lowercase extension including dot for a file name or path.
func ExtOf(name string) string {
	return strings.ToLower(path.Ext(name))
}

// MIMEOf returns the MIME type for an extension (with or without a leading dot).
func MIMEOf(ext string) string {
	if ext == "" {
		return "application/octet-stream"
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	if m, ok := MIMETable[strings.ToLower(ext)]; ok {
		return m
	}
	return "application/octet-stream"
}

// BaseMIME strips any parameters from a MIME type.
func BaseMIME(m string) string {
	if i := strings.IndexByte(m, ';'); i >= 0 {
		return strings.TrimSpace(m[:i])
	}
	return strings.TrimSpace(m)
}

// PreviewTypeOf is the single authoritative extension-to-previewType table (AD-8).
func PreviewTypeOf(extOrName string) string {
	ext := extOrName
	if !strings.HasPrefix(ext, ".") || strings.Contains(extOrName, "/") || len(extOrName) > 10 {
		ext = ExtOf(extOrName)
	}
	ext = strings.ToLower(ext)
	switch ext {
	case ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".vsd", ".vsdx", ".xmind",
		".rtf", ".odt", ".ods", ".odp":
		return model.PreviewOffice
	case ".pdf":
		return model.PreviewPDF
	case ".svg":
		return model.PreviewSVG
	case ".jpg", ".jpeg", ".png", ".gif", ".bmp", ".webp", ".ico":
		return model.PreviewImage
	case ".md", ".markdown":
		return model.PreviewMarkdown
	case ".txt", ".text":
		return model.PreviewText
	case ".sql", ".java", ".cs", ".cpp", ".mm", ".h", ".c", ".js", ".mjs", ".ts", ".tsx", ".jsx",
		".css", ".scss", ".less", ".log", ".json", ".xml", ".yaml", ".yml", ".toml", ".ini",
		".conf", ".sh", ".bash", ".bat", ".ps1", ".py", ".go", ".rs", ".rb", ".php", ".html", ".htm",
		".vue", ".diff", ".patch":
		return model.PreviewCode
	default:
		return model.PreviewDownload
	}
}

// IsImageExt reports whether ext is a raster image.
func IsImageExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg", ".png", ".gif", ".bmp", ".webp", ".ico":
		return true
	}
	return false
}

// IsSvgExt reports whether ext is svg.
func IsSvgExt(ext string) bool {
	return strings.ToLower(ext) == ".svg"
}

// IsTextPreview reports whether previewType is text-based and can be fetched via JSON API.
func IsTextPreview(previewType string) bool {
	return previewType == model.PreviewMarkdown || previewType == model.PreviewText || previewType == model.PreviewCode
}

// IsActiveContentMIME reports whether a MIME type can execute scripts when rendered inline.
func IsActiveContentMIME(mime string) bool {
	base := BaseMIME(mime)
	switch base {
	case "text/html", "application/xhtml+xml", "image/svg+xml", "application/xml", "text/xml":
		return true
	}
	return strings.HasSuffix(base, "+xml")
}

// CatalogIncluded reports whether a file is included in the markdown catalog.
func CatalogIncluded(ext string) bool {
	ext = strings.ToLower(ext)
	switch ext {
	case ".md", ".markdown", ".txt", ".text":
		return true
	}
	switch PreviewTypeOf(ext) {
	case model.PreviewOffice, model.PreviewPDF, model.PreviewImage, model.PreviewSVG:
		return true
	}
	return false
}

// IsMarkdownHeuristic detects markdown-ish plain text content (used for .txt rendering).
func IsMarkdownHeuristic(content string) bool {
	trimmed := strings.TrimLeft(content, "\uFEFF \t\r\n")
	if trimmed == "" {
		return false
	}
	lines := strings.Split(trimmed, "\n")
	mdSignals := 0
	for _, line := range lines {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "# ") || strings.HasPrefix(l, "## ") || strings.HasPrefix(l, "### ") {
			mdSignals += 2
		}
		if strings.HasPrefix(l, "- ") || strings.HasPrefix(l, "* ") || strings.HasPrefix(l, "1. ") {
			mdSignals++
		}
		if strings.Contains(l, "](") || strings.Contains(l, "```") {
			mdSignals += 2
		}
		if mdSignals >= 2 {
			return true
		}
	}
	return false
}
