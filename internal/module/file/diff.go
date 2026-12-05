package file

import (
	"ezpanel/internal/response"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

const diffMaxBytes = 512 * 1024

type DiffLine struct {
	Type  string `json:"type"` // "equal" | "add" | "del"
	LineA int    `json:"lineA,omitempty"`
	LineB int    `json:"lineB,omitempty"`
	Text  string `json:"text"`
}

func (m *Module) diffFiles(c *gin.Context) {
	var req struct {
		PathA string `json:"pathA"`
		PathB string `json:"pathB"`
	}
	if !response.Bind(c, &req) {
		return
	}
	if req.PathA == "" || req.PathB == "" {
		response.FailEvent(c, response.Invalid, "api.please_provide_a_path_to_the_two")
		return
	}

	contentA, nameA, ok := m.readDiffFile(c, req.PathA)
	if !ok {
		return
	}
	contentB, nameB, ok := m.readDiffFile(c, req.PathB)
	if !ok {
		return
	}

	linesA := splitDiffLines(contentA)
	linesB := splitDiffLines(contentB)
	diffLines := computeLineDiff(linesA, linesB)

	added, removed := 0, 0
	for _, dl := range diffLines {
		switch dl.Type {
		case "add":
			added++
		case "del":
			removed++
		}
	}

	response.OK(c, gin.H{
		"pathA":    req.PathA,
		"pathB":    req.PathB,
		"nameA":    nameA,
		"nameB":    nameB,
		"contentA": contentA,
		"contentB": contentB,
		"lines":    diffLines,
		"added":    added,
		"removed":  removed,
	})
}

func (m *Module) readDiffFile(c *gin.Context, rawPath string) (string, string, bool) {
	path, err := m.policy.Check(rawPath, false)
	if err != nil {
		fail(c, err)
		return "", "", false
	}
	info, err := os.Stat(path)
	if err != nil {
		fail(c, err)
		return "", "", false
	}
	if !info.Mode().IsRegular() {
		response.FailEvent(c, response.Invalid, "api.only_comparison_of_normal_text_files_is", filepath.Base(path))
		return "", "", false
	}
	if info.Size() > diffMaxBytes {
		response.FailEvent(c, response.TooLarge, "api.file_exceeds_the_512kb_comparison_limit", filepath.Base(path))
		return "", "", false
	}
	f, err := os.Open(path)
	if err != nil {
		fail(c, err)
		return "", "", false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, diffMaxBytes+1))
	if err != nil {
		fail(c, err)
		return "", "", false
	}
	if len(b) > diffMaxBytes {
		response.FailEvent(c, response.TooLarge, "api.file_exceeds_the_512kb_comparison_limit", filepath.Base(path))
		return "", "", false
	}
	if !utf8.Valid(b) || strings.ContainsRune(string(b), 0) {
		response.FailEvent(c, response.Invalid, "api.only_utf_8_text_file_comparison_is", filepath.Base(path))
		return "", "", false
	}
	return string(b), filepath.Base(path), true
}

func splitDiffLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// computeLineDiff computes an LCS line diff, falling back to prefix/suffix diff for very large inputs.
func computeLineDiff(a, b []string) []DiffLine {
	// Trim common prefix and suffix to keep DP matrix small.
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}

	var result []DiffLine
	for i := 0; i < prefix; i++ {
		result = append(result, DiffLine{Type: "equal", LineA: i + 1, LineB: i + 1, Text: a[i]})
	}

	midA := a[prefix : len(a)-suffix]
	midB := b[prefix : len(b)-suffix]
	n, m := len(midA), len(midB)

	if n == 0 {
		for j := 0; j < m; j++ {
			result = append(result, DiffLine{Type: "add", LineB: prefix + j + 1, Text: midB[j]})
		}
	} else if m == 0 {
		for i := 0; i < n; i++ {
			result = append(result, DiffLine{Type: "del", LineA: prefix + i + 1, Text: midA[i]})
		}
	} else if int64(n)*int64(m) > 4_000_000 {
		// Fallback for huge diffs: emit deletions then additions for the middle region.
		for i := 0; i < n; i++ {
			result = append(result, DiffLine{Type: "del", LineA: prefix + i + 1, Text: midA[i]})
		}
		for j := 0; j < m; j++ {
			result = append(result, DiffLine{Type: "add", LineB: prefix + j + 1, Text: midB[j]})
		}
	} else {
		dp := make([][]int, n+1)
		for i := range dp {
			dp[i] = make([]int, m+1)
		}
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if midA[i] == midB[j] {
					dp[i][j] = dp[i+1][j+1] + 1
				} else if dp[i+1][j] >= dp[i][j+1] {
					dp[i][j] = dp[i+1][j]
				} else {
					dp[i][j] = dp[i][j+1]
				}
			}
		}
		i, j := 0, 0
		for i < n && j < m {
			if midA[i] == midB[j] {
				result = append(result, DiffLine{Type: "equal", LineA: prefix + i + 1, LineB: prefix + j + 1, Text: midA[i]})
				i++
				j++
			} else if dp[i+1][j] >= dp[i][j+1] {
				result = append(result, DiffLine{Type: "del", LineA: prefix + i + 1, Text: midA[i]})
				i++
			} else {
				result = append(result, DiffLine{Type: "add", LineB: prefix + j + 1, Text: midB[j]})
				j++
			}
		}
		for i < n {
			result = append(result, DiffLine{Type: "del", LineA: prefix + i + 1, Text: midA[i]})
			i++
		}
		for j < m {
			result = append(result, DiffLine{Type: "add", LineB: prefix + j + 1, Text: midB[j]})
			j++
		}
	}

	for k := 0; k < suffix; k++ {
		idxA := len(a) - suffix + k
		idxB := len(b) - suffix + k
		result = append(result, DiffLine{Type: "equal", LineA: idxA + 1, LineB: idxB + 1, Text: a[idxA]})
	}

	return result
}
