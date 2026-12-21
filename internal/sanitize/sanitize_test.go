package sanitize

import (
    "strings"
	  "testing"
)

func TestPathDoesNotRetainUnsafeCharacters(t *testing.T) {
    tests := []string{
			"../../etc/passwd",
			"../../My Podcast/episode?.mp3",
			"hello world",
			"file:name|with&symbols",
			"",
		}

		for _, input := range tests {
		    t.Run(input, func(t *testing.T) {
					  got := Path(input)

						if strings.Contains(got, "..") {
							  t.Errorf("Path(%q) = %q; contains traversal", input, got)
						}

						if strings.ContainsAny(got, " \t\r\n") {
							  t.Errorf("Path(%q) = %q; contains whitepsace", input, got)
						}
				})
		}
}

func TestNameProducesSafeFilename(t *testing.T) {
	  tests := []string{
			"../../episode.mp3",
			"Some Podcast/An Episode.mp3",
			"episode:name?.mp3",
			"../../etc/passwd",
			"",
		}

		for _, input := range tests {
			  t.Run(input, func(t *testing.T) {
					  got := Name(input)

						if strings.ContainsAny(got, `/\`) {
							  t.Errorf("Name(%q) = %q; contains path separator", input, got)
						}

						if strings.Contains(got, "..") {
							  t.Errorf("Name(%q) = %q; contains traversal", input, got)
						}

						if strings.ContainsAny(got, " \t\r\n") {
							  t.Errorf("Name(%q) = %q; contains whitespace", input, got)
						}
				})
		}
}

func TestAccents(t *testing.T) {
	  tests := []struct {
			  input string
			  want  string
		}{
			  {"Café", "Cafe"},
				{"Björk", "Bjoerk"},
				{"Straße", "Strasse"},
				{"Æther", "AEther"},
				{"Podcast", "Podcast"},
		}

		for _, tt := range tests {
			  t.Run(tt.input, func(t *testing.T) {
					  if got := Accents(tt.input); got != tt.want {
							  t.Errorf("Accents(%q) = %q, want %q",
							      tt.input, got, tt.want)
						}
				})
		}
}

func TestHTMLAllowingBlocksDangerousContent(t *testing.T) {
	  input := `<p>Hellow</p>
		<script>alert("xss")</script>
		<iframe src="https://evil.example"></iframe>
		<strong>World</strong>`

		got, err := HTMLAllowing(input)
		if err != nil {
			  t.Fatal(err)
		}

		for _, forbidden := range []string{
			  "<script",
				"</script",
				"<iframe",
				"evil.example",
				"alert(",
		} {
			  if strings.Contains(strings.ToLower(got), forbidden) {
					  t.Errorf("sanitized HTML contains %q: %s",
					      forbidden, got)
				}
		}

		if !strings.Contains(got, "<p>") ||
		       !strings.Contains(got, "<strong>") {
					 t.Errorf("expected safe formatting to be retained: %s", got)
					 }
}

func TestHTMLAllowingRejectsDangerousAttributes(t *testing.T) {
	  input := `<a href="javascript:alert(1)" onclick="alert(2)">Click</a>
		<img src="data:text/html,bad", onerror="alert(3)">`

		got, err := HTMLAllowing(input)
		if err != nil {
			  t.Fatal(err)
		}

		lower := strings.ToLower(got)

		for _, forbidden := range []string{
			  "javascript:",
				"data:",
				"onclick",
				"onerror",
		} {
			  if strings.Contains(lower, forbidden) {
					  t.Errorf("dangerous attribute retained: %q in %s",
					          forbidden, got)
				}
		}
}
