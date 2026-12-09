// Copyright 2026 The casbin Authors. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package object

import (
	"fmt"
	"strings"
)

const (
	diffContextLines = 3
	// diffMaxCells bounds the table of the longest common subsequence; a bigger change is shown
	// as all its old lines removed and all its new lines added
	diffMaxCells = 4000000
)

type diffLine struct {
	kind byte
	text string
}

func splitDiffLines(s string) []string {
	if s == "" {
		return []string{}
	}
	lines := strings.SplitAfter(s, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func getDiffLines(a []string, b []string) []diffLine {
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}

	res := []diffLine{}
	for _, line := range a[:prefix] {
		res = append(res, diffLine{' ', line})
	}

	x := a[prefix : len(a)-suffix]
	y := b[prefix : len(b)-suffix]
	if len(x)*len(y) > diffMaxCells {
		for _, line := range x {
			res = append(res, diffLine{'-', line})
		}
		for _, line := range y {
			res = append(res, diffLine{'+', line})
		}
	} else {
		// lengths[i][j] is the longest common subsequence of x[i:] and y[j:]
		width := len(y) + 1
		lengths := make([]int32, (len(x)+1)*width)
		for i := len(x) - 1; i >= 0; i-- {
			for j := len(y) - 1; j >= 0; j-- {
				if x[i] == y[j] {
					lengths[i*width+j] = lengths[(i+1)*width+j+1] + 1
				} else {
					lengths[i*width+j] = max(lengths[(i+1)*width+j], lengths[i*width+j+1])
				}
			}
		}

		i, j := 0, 0
		for i < len(x) && j < len(y) {
			switch {
			case x[i] == y[j]:
				res = append(res, diffLine{' ', x[i]})
				i++
				j++
			case lengths[(i+1)*width+j] >= lengths[i*width+j+1]:
				res = append(res, diffLine{'-', x[i]})
				i++
			default:
				res = append(res, diffLine{'+', y[j]})
				j++
			}
		}
		for ; i < len(x); i++ {
			res = append(res, diffLine{'-', x[i]})
		}
		for ; j < len(y); j++ {
			res = append(res, diffLine{'+', y[j]})
		}
	}

	for _, line := range a[len(a)-suffix:] {
		res = append(res, diffLine{' ', line})
	}
	return res
}

func getHunkRange(start int, count int) string {
	if count == 0 {
		return fmt.Sprintf("%d,0", start)
	}
	if count == 1 {
		return fmt.Sprintf("%d", start+1)
	}
	return fmt.Sprintf("%d,%d", start+1, count)
}

// getUnifiedDiff returns the change from a to b as a unified diff, "" when they are the same.
func getUnifiedDiff(path string, a string, b string) string {
	if a == b {
		return ""
	}
	lines := getDiffLines(splitDiffLines(a), splitDiffLines(b))

	// aBefore[k] and bBefore[k] are how many old and new lines come before lines[k]
	aBefore := make([]int, len(lines)+1)
	bBefore := make([]int, len(lines)+1)
	for k, line := range lines {
		aBefore[k+1], bBefore[k+1] = aBefore[k], bBefore[k]
		if line.kind != '+' {
			aBefore[k+1]++
		}
		if line.kind != '-' {
			bBefore[k+1]++
		}
	}

	var sb strings.Builder
	from := "a/" + strings.TrimPrefix(path, "/")
	to := "b/" + strings.TrimPrefix(path, "/")
	if a == "" {
		from = "/dev/null"
	}
	sb.WriteString(fmt.Sprintf("--- %s\n+++ %s\n", from, to))

	k := 0
	for k < len(lines) {
		if lines[k].kind == ' ' {
			k++
			continue
		}
		start := max(0, k-diffContextLines)
		end := k
		for end < len(lines) {
			if lines[end].kind != ' ' {
				end++
				continue
			}
			next := end
			for next < len(lines) && lines[next].kind == ' ' {
				next++
			}
			if next < len(lines) && next-end <= 2*diffContextLines {
				end = next
				continue
			}
			end = min(len(lines), end+diffContextLines)
			break
		}

		sb.WriteString(fmt.Sprintf("@@ -%s +%s @@\n", getHunkRange(aBefore[start], aBefore[end]-aBefore[start]), getHunkRange(bBefore[start], bBefore[end]-bBefore[start])))
		for _, line := range lines[start:end] {
			sb.WriteByte(line.kind)
			sb.WriteString(line.text)
			if !strings.HasSuffix(line.text, "\n") {
				sb.WriteString("\n\\ No newline at end of file\n")
			}
		}
		k = end
	}
	return sb.String()
}

// countDiffLines counts the lines a unified diff adds and removes.
func countDiffLines(diff string) (int, int) {
	added, removed := 0, 0
	for _, line := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+++ ") || strings.HasPrefix(line, "--- "):
		case strings.HasPrefix(line, "+"):
			added++
		case strings.HasPrefix(line, "-"):
			removed++
		}
	}
	return added, removed
}
