package gitservice

import (
	"bufio"
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

func parseUnifiedDiff(path, baseline string, raw []byte) Diff {
	diff := Diff{Path: path, Baseline: baseline, Hunks: []Hunk{}}
	if bytes.Contains(raw, []byte("Binary files ")) || bytes.Contains(raw, []byte("GIT binary patch")) {
		diff.Binary = true
		return diff
	}
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)
	var current *Hunk
	oldLine, newLine := 0, 0
	combinedPrefixWidth := 0
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "@@ ") {
			oldLine, newLine = parseHunkHeader(line)
			combinedPrefixWidth = 0
			diff.Hunks = append(diff.Hunks, Hunk{ID: fmt.Sprintf("hunk-%d", len(diff.Hunks)+1), Header: line})
			current = &diff.Hunks[len(diff.Hunks)-1]
			continue
		}
		if strings.HasPrefix(line, "@@@ ") {
			combinedPrefixWidth = combinedDiffPrefixWidth(line)
			diff.Hunks = append(diff.Hunks, Hunk{ID: fmt.Sprintf("hunk-%d", len(diff.Hunks)+1), Header: line})
			current = &diff.Hunks[len(diff.Hunks)-1]
			continue
		}
		if current == nil {
			continue
		}
		if combinedPrefixWidth > 0 {
			current.Lines = append(current.Lines, parseCombinedDiffLine(line, combinedPrefixWidth))
			continue
		}
		entry := DiffLine{Kind: "header", Content: line}
		switch {
		case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
			entry.Kind = "addition"
			entry.Content = strings.TrimPrefix(line, "+")
			entry.NewNumber = intPointer(newLine)
			newLine++
		case strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---"):
			entry.Kind = "deletion"
			entry.Content = strings.TrimPrefix(line, "-")
			entry.OldNumber = intPointer(oldLine)
			oldLine++
		case strings.HasPrefix(line, " "):
			entry.Kind = "context"
			entry.Content = strings.TrimPrefix(line, " ")
			entry.OldNumber = intPointer(oldLine)
			entry.NewNumber = intPointer(newLine)
			oldLine++
			newLine++
		}
		current.Lines = append(current.Lines, entry)
	}
	if scanner.Err() != nil {
		diff.Truncated = true
	}
	return diff
}

func combinedDiffPrefixWidth(header string) int {
	markers := 0
	for markers < len(header) && header[markers] == '@' {
		markers++
	}
	if markers < 3 {
		return 0
	}
	return markers - 1
}

func parseCombinedDiffLine(line string, prefixWidth int) DiffLine {
	entry := DiffLine{Kind: "header", Content: line}
	if line == `\ No newline at end of file` || len(line) < prefixWidth {
		return entry
	}
	prefix := line[:prefixWidth]
	for _, marker := range prefix {
		if marker != ' ' && marker != '+' && marker != '-' {
			return entry
		}
	}
	// Keep the combined parent columns in the rendered content. They are the
	// only indication of which side contributed a conflict-marker line.
	entry.Content = line
	hasAddition := strings.Contains(prefix, "+")
	hasDeletion := strings.Contains(prefix, "-")
	switch {
	case hasAddition && !hasDeletion:
		entry.Kind = "addition"
	case hasDeletion && !hasAddition:
		entry.Kind = "deletion"
	case !hasAddition && !hasDeletion:
		entry.Kind = "context"
	}
	return entry
}

func parseHunkHeader(header string) (int, int) {
	fields := strings.Fields(header)
	if len(fields) < 3 {
		return 0, 0
	}
	return parseRangeStart(fields[1]), parseRangeStart(fields[2])
}

func parseRangeStart(value string) int {
	value = strings.TrimLeft(value, "+-")
	start, _, _ := strings.Cut(value, ",")
	number, _ := strconv.Atoi(start)
	return number
}

func parseCommits(raw []byte) []Commit {
	records := bytes.Split(raw, []byte{0x1e})
	commits := make([]Commit, 0, len(records))
	for _, record := range records {
		record = bytes.TrimSpace(record)
		if len(record) == 0 {
			continue
		}
		fields := bytes.Split(record, []byte{0})
		if len(fields) < 8 {
			continue
		}
		commit := Commit{
			SHA: string(fields[0]), ShortSHA: string(fields[1]), Message: string(fields[2]),
			Description: strings.TrimSpace(string(fields[3])), Author: string(fields[4]), AuthoredAt: string(fields[5]),
			Parents: strings.Fields(string(fields[6])), Lane: 0,
			Refs: parseCommitRefs(string(fields[7])),
		}
		commits = append(commits, commit)
	}
	return commits
}

func parseBranches(raw []byte) []Branch {
	lines := bytes.Split(raw, []byte{'\n'})
	branches := make([]Branch, 0, len(lines))
	for _, line := range lines {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		fields := bytes.Split(line, []byte{0})
		if len(fields) < 4 {
			continue
		}
		refname := string(fields[1])
		kind := "local"
		name := strings.TrimPrefix(refname, "refs/heads/")
		if strings.HasPrefix(refname, "refs/remotes/") {
			kind = "remote"
			name = strings.TrimPrefix(refname, "refs/remotes/")
		}
		branches = append(branches, Branch{Name: name, Kind: kind, Current: string(fields[2]) == "*", Upstream: string(fields[3])})
	}
	return branches
}

func parseConfiguredRemotes(raw []byte) []string {
	lines := bytes.Split(raw, []byte{'\n'})
	remotes := make([]string, 0, len(lines))
	seen := make(map[string]struct{}, len(lines))
	for _, line := range lines {
		name := strings.TrimSpace(string(line))
		if name == "" {
			continue
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		remotes = append(remotes, name)
	}
	return remotes
}

func intPointer(value int) *int { return &value }

func applyDiffLineLimit(diff *Diff, maximum int) {
	if diff == nil || maximum <= 0 {
		return
	}
	remaining := maximum
	for index := range diff.Hunks {
		lines := diff.Hunks[index].Lines
		if len(lines) <= remaining {
			remaining -= len(lines)
			continue
		}
		if remaining < 0 {
			remaining = 0
		}
		diff.Hunks[index].Lines = lines[:remaining]
		diff.Hunks = diff.Hunks[:index+1]
		diff.Truncated = true
		return
	}
}
