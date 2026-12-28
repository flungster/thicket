package transfer

import (
	"strings"
	"testing"
)

// The PDF conversion of the Thicket extensions (MD§5.1): callouts, toggles,
// page links, embeds, view fences and attachment URLs become forms Pandoc
// understands, with no text lost.
func TestToPandocMarkdown(t *testing.T) {
	const id = "0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e"
	const otherID = "0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4f"

	staged := map[string]string{}
	sink := func(fileID, urlName string) (string, bool) {
		name := "asset-" + fileID[:4]
		if urlName != "" {
			name = urlName
		}
		staged[fileID] = name
		return name, true
	}

	body := strings.Join([]string{
		"See [[Setup Guide|" + id + "]] and [[Other Page]].",
		"",
		"> [!WARNING] Disk full",
		"> Rotate the drives.",
		">",
		"> [!TIP]",
		"",
		"<details>",
		"<summary>More</summary>",
		"",
		"Hidden **text** stays.",
		"",
		"</details>",
		"",
		"![[Setup Guide|" + id + "]]",
		"",
		"```thicket-view",
		"collection: " + id,
		"view: " + otherID,
		"```",
		"",
		"![Diagram](/api/v1/files/" + id + "/diagram.png)",
		"",
		"[Log file](/api/v1/files/" + otherID + ") and ![[gone.png]].",
	}, "\n")

	got := toPandocMarkdown(body, "https://thicket.example", sink)

	for _, want := range []string{
		"See Setup Guide and Other Page.", // links keep their text
		"> **Disk full**",                 // callout title
		"> **TIP**",                       // callout without title
		"> Rotate the drives.",            // callout body
		"**More**",                        // toggle summary
		"Hidden **text** stays.",          // toggle body
		pandocEmbedPlaceholder,            // embed + view fence
		"![Diagram](diagram.png)",         // image asset reference
		"[Log file](https://thicket.example/api/v1/files/" + otherID + ")",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	// The page embed, the view fence and the missing picture's embed.
	if n := strings.Count(got, pandocEmbedPlaceholder); n != 3 {
		t.Errorf("placeholders = %d, want 3:\n%s", n, got)
	}
	for _, gone := range []string{"[[", "]]", "![[", "<details>", "[!WARNING]", "thicket-view", "/api/v1/files/" + id} {
		if strings.Contains(got, gone) {
			t.Errorf("%q survived:\n%s", gone, got)
		}
	}
	if staged[id] != "diagram.png" {
		t.Errorf("staged name = %q", staged[id])
	}
}

func TestToPandocMarkdownWithoutBaseURL(t *testing.T) {
	const id = "0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e"
	got := toPandocMarkdown("[Log](/api/v1/files/"+id+")", "", func(string, string) (string, bool) {
		return "x", true
	})
	if got != "Log" {
		t.Errorf("got %q, want the plain text", got)
	}
}

func TestToPandocMarkdownMissingAsset(t *testing.T) {
	const id = "0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e"
	got := toPandocMarkdown("![Alt](/api/v1/files/"+id+"/x.png)", "", func(string, string) (string, bool) {
		return "", false
	})
	if got != "Alt" {
		t.Errorf("got %q, want the alt text", got)
	}
}
