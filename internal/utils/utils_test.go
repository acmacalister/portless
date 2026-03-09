package utils

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEscapeHTML(t *testing.T) {
	tests := []struct {
		input, expected string
	}{
		{"<script>alert(1)</script>", "&lt;script&gt;alert(1)&lt;/script&gt;"},
		{"foo & bar", "foo &amp; bar"},
		{`"hello" & 'world'`, "&quot;hello&quot; &amp; &#39;world&#39;"},
		{"", ""},
		{"hello world", "hello world"},
	}
	for _, tc := range tests {
		got := EscapeHTML(tc.input)
		assert.Equal(t, tc.expected, got, "EscapeHTML(%q)", tc.input)
	}
}

func TestFormatURL(t *testing.T) {
	tests := []struct {
		hostname  string
		proxyPort int
		tls       bool
		expected  string
	}{
		{"myapp.localhost", 80, false, "http://myapp.localhost"},
		{"myapp.localhost", 1355, false, "http://myapp.localhost:1355"},
		{"myapp.localhost", 8080, false, "http://myapp.localhost:8080"},
		{"myapp.localhost", 3000, false, "http://myapp.localhost:3000"},
		{"myapp.localhost", 443, true, "https://myapp.localhost"},
		{"myapp.localhost", 1355, true, "https://myapp.localhost:1355"},
	}
	for _, tc := range tests {
		got := FormatURL(tc.hostname, tc.proxyPort, tc.tls)
		assert.Equal(t, tc.expected, got, "FormatURL(%q, %d, %v)", tc.hostname, tc.proxyPort, tc.tls)
	}
}

func TestParseHostname(t *testing.T) {
	tests := []struct {
		input    string
		expected string
		errMsg   string
	}{
		{"myapp", "myapp.localhost", ""},
		{"myapp.localhost", "myapp.localhost", ""},
		{"http://myapp", "myapp.localhost", ""},
		{"https://myapp", "myapp.localhost", ""},
		{"myapp/some/path", "myapp.localhost", ""},
		{"http://myapp.localhost/path", "myapp.localhost", ""},
		{"MyApp", "myapp.localhost", ""},
		{"api.myapp", "api.myapp.localhost", ""},
		{"my-app", "my-app.localhost", ""},
		{"123", "123.localhost", ""},
		{"https://test.localhost", "test.localhost", ""},
		{strings.Repeat("a", 63), strings.Repeat("a", 63) + ".localhost", ""},
		// Error cases
		{"", "", "hostname cannot be empty"},
		{"   ", "", "hostname cannot be empty"},
		{"my app", "", "invalid hostname"},
		{"-myapp", "", "invalid hostname"},
		{"myapp-", "", "invalid hostname"},
		{"my@app", "", "invalid hostname"},
		{"my..app", "", "consecutive dots are not allowed"},
		{strings.Repeat("a", 64), "", "exceeds 63-character DNS limit"},
		{"prefix." + strings.Repeat("a", 64), "", "exceeds 63-character DNS limit"},
	}
	for _, tc := range tests {
		got, err := ParseHostname(tc.input)
		if tc.errMsg != "" {
			require.Error(t, err, "ParseHostname(%q) expected error", tc.input)
			assert.Contains(t, err.Error(), tc.errMsg, "ParseHostname(%q)", tc.input)
		} else {
			require.NoError(t, err, "ParseHostname(%q)", tc.input)
			assert.Equal(t, tc.expected, got, "ParseHostname(%q)", tc.input)
		}
	}
}
