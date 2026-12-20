package render

import (
	"html/template"

	"github.com/microcosm-cc/bluemonday"
	"github.com/russross/blackfriday/v2"
)

var htmlSanitizer = bluemonday.UGCPolicy()

// Markdown converts markdown text to safe HTML for use in templates.
func Markdown(markdown string) template.HTML {
	return renderMarkdownWithExtensions(markdown, blackfriday.CommonExtensions)
}

// RenderMessage converts Discord-style message text to safe HTML while
// preserving the single line breaks people expect from chat messages.
func RenderMessage(message string) template.HTML {
	return renderMarkdownWithExtensions(message, blackfriday.CommonExtensions|blackfriday.HardLineBreak)
}

func renderMarkdownWithExtensions(markdown string, extensions blackfriday.Extensions) template.HTML {
	unsafe := blackfriday.Run([]byte(markdown), blackfriday.WithExtensions(extensions))
	return template.HTML(htmlSanitizer.SanitizeBytes(unsafe))
}
