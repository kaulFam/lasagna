package doclinks

import (
	"encoding/json"
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

func obj(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// Published docs are recorded with their titles; reads, local file edits
// and the API endpoint itself are not.
func TestCapture(t *testing.T) {
	for _, tc := range []struct {
		name, tool, input, response string
		want                        []Found
	}{
		{
			name:     "artifact publish",
			tool:     "Artifact",
			input:    `{"action":"publish","file_path":"/tmp/x/spike-results.html","icon":"chart"}`,
			response: `"Published https://claude.ai/code/artifact/0b1c2d3e-aaaa-bbbb-cccc-1234567890ab (private)."`,
			want:     []Found{{URL: "https://claude.ai/code/artifact/0b1c2d3e-aaaa-bbbb-cccc-1234567890ab", Title: "spike-results", Kind: api.LinkArtifact}},
		},
		{
			name:  "confluence create through MCP",
			tool:  "mcp__claude_ai_Atlassian_MCP__createConfluenceContent",
			input: `{"spaceKey":"ENG","title":"RFC: Lasagna","body":"see https://acme.atlassian.net/wiki/spaces/ENG/pages/1/Old+Page"}`,
			response: `{"id":"5001","title":"RFC: Lasagna",
				"_links":{"base":"https://acme.atlassian.net/wiki","webui":"/spaces/ENG/pages/5001/RFC+Lasagna"}}`,
			want: []Found{{URL: "https://acme.atlassian.net/wiki/spaces/ENG/pages/5001/RFC+Lasagna", Title: "RFC: Lasagna", Kind: api.LinkWiki}},
		},
		{
			name:     "confluence read is ignored",
			tool:     "mcp__claude_ai_Atlassian_MCP__getConfluenceContent",
			input:    `{"url":"https://acme.atlassian.net/wiki/spaces/ENG/pages/9/Runbook"}`,
			response: `{"title":"Runbook","_links":{"base":"https://acme.atlassian.net/wiki","webui":"/spaces/ENG/pages/9/Runbook"}}`,
		},
		{
			name:     "a link written into a local file is ignored",
			tool:     "Write",
			input:    `{"file_path":"/w/notes.md","content":"https://claude.ai/artifact/abc123"}`,
			response: `{}`,
		},
		{
			name:     "curl POST to the Confluence API",
			tool:     "Bash",
			input:    `{"command":"curl -s -u \"$E:$T\" -X POST \"https://acme.atlassian.net/wiki/rest/api/content\" -H 'Content-Type: application/json' -d @page.json"}`,
			response: `{"stdout":"{\"id\":\"777\",\"title\":\"Spike results\",\"_links\":{\"base\":\"https://acme.atlassian.net/wiki\",\"webui\":\"/spaces/ENG/pages/777/Spike+results\"}}","stderr":""}`,
			want:     []Found{{URL: "https://acme.atlassian.net/wiki/spaces/ENG/pages/777/Spike+results", Title: "Spike results", Kind: api.LinkWiki}},
		},
		{
			name:     "curl GET of a page is ignored",
			tool:     "Bash",
			input:    `{"command":"curl -s https://acme.atlassian.net/wiki/rest/api/content/777"}`,
			response: `{"stdout":"{\"_links\":{\"base\":\"https://acme.atlassian.net/wiki\",\"webui\":\"/spaces/ENG/pages/777/X\"}}"}`,
		},
		{
			name:     "google doc create",
			tool:     "mcp__claude_ai_Google_Drive__create_file",
			input:    `{"name":"Plan","mimeType":"application/vnd.google-apps.document"}`,
			response: `{"id":"1AbC","webViewLink":"https://docs.google.com/document/d/1AbCdEfGhIjKlMnOp/edit?usp=drivesdk"}`,
			want:     []Found{{URL: "https://docs.google.com/document/d/1AbCdEfGhIjKlMnOp/edit?usp=drivesdk", Title: "Google Doc", Kind: api.LinkDoc}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Capture(tc.tool, obj(t, tc.input), obj(t, tc.response))
			if len(got) != len(tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("got %+v, want %+v", got[i], tc.want[i])
				}
			}
		})
	}
}
