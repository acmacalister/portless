package pages

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRenderPage(t *testing.T) {
	t.Run("contains DOCTYPE", func(t *testing.T) {
		html := RenderPage(404, "Not Found", "<p>body</p>")
		assert.True(t, strings.HasPrefix(html, "<!DOCTYPE html>"))
	})

	t.Run("contains status code in title", func(t *testing.T) {
		html := RenderPage(404, "Not Found", "<p>body</p>")
		assert.Contains(t, html, "<title>404 - Not Found</title>")
	})

	t.Run("contains body content", func(t *testing.T) {
		html := RenderPage(502, "Bad Gateway", `<div class="content">test-body</div>`)
		assert.Contains(t, html, "test-body")
	})

	t.Run("contains status code in hero", func(t *testing.T) {
		html := RenderPage(508, "Loop Detected", "<p>loop</p>")
		assert.Contains(t, html, "<h1>508</h1>")
		assert.Contains(t, html, "<h2>Loop Detected</h2>")
	})

	t.Run("contains portless footer", func(t *testing.T) {
		html := RenderPage(200, "OK", "<p>ok</p>")
		assert.Contains(t, html, "portless")
	})

	t.Run("contains styles", func(t *testing.T) {
		html := RenderPage(404, "Not Found", "<p>body</p>")
		assert.Contains(t, html, "<style>")
	})

	t.Run("different status codes render correctly", func(t *testing.T) {
		for _, code := range []int{400, 404, 502, 508} {
			html := RenderPage(code, "Test", "<p>test</p>")
			assert.Contains(t, html, "<h1>"+itoa(code)+"</h1>")
		}
	})
}
