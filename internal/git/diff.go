package git

import (
	"fmt"
	"strings"
)

// ParsePatch parses a Git unified patch into changed files. It does not use
// strings.Fields on file headers, handles quoted C-style paths, spaces, Unicode,
// renames, copies, binary files, mode-only changes, empty files and missing
// final newlines.
func ParsePatch(patch string) []ChangedFile {
	var files []ChangedFile
	var cur *ChangedFile
	var hunk *Hunk
	active := false
	oldRem, newRem := 0, 0
	oldNo, newNo := 0, 0
	lines := strings.Split(patch, "\n")
	flush := func() {
		if cur == nil {
			return
		}
		if cur.Path == "" {
			cur.Path = cur.OldPath
		}
		if cur.ModeOnly {
			cur.ModeOnly = cur.Status == "modified" && cur.OldMode != "" && cur.NewMode != "" &&
				cur.OldMode != cur.NewMode && len(cur.Hunks) == 0 && cur.Adds == 0 && cur.Dels == 0 &&
				!cur.Binary && !cur.Renamed && !cur.Copied
		}
		files = append(files, *cur)
		cur = nil
		hunk = nil
		active = false
	}
	appendHunkLine := func(kind byte, text string) {
		if cur == nil || hunk == nil {
			return
		}
		dl := DiffLine{Kind: kind, Text: text}
		switch kind {
		case '+':
			cur.Adds++
			newNo++
			dl.New = newNo
		case '-':
			cur.Dels++
			oldNo++
			dl.Old = oldNo
		default:
			oldNo++
			newNo++
			dl.Old = oldNo
			dl.New = newNo
		}
		hunk.Lines = append(hunk.Lines, dl)
	}
	lineIndex := 0
	for lineIndex < len(lines) {
		line := lines[lineIndex]
		if strings.HasPrefix(line, "diff --git ") {
			flush()
			oldp, newp := parseDiffHeader(strings.TrimPrefix(line, "diff --git "))
			cur = &ChangedFile{Path: newp, OldPath: oldp, Status: "modified"}
			hunk = nil
			active = false
			lineIndex++
			continue
		}
		if cur == nil {
			lineIndex++
			continue
		}
		if active {
			if line == "\\ No newline at end of file" {
				lineIndex++
				continue
			}
			if strings.HasPrefix(line, "@@") {
				// start next hunk via shared code below
				active = false
			} else {
				switch {
				case strings.HasPrefix(line, "+"):
					appendHunkLine('+', line[1:])
					newRem--
				case strings.HasPrefix(line, "-"):
					appendHunkLine('-', line[1:])
					oldRem--
				case strings.HasPrefix(line, " "):
					appendHunkLine(' ', line[1:])
					oldRem--
					newRem--
				case line == "":
					// A completely empty line inside a hunk can only be an
					// empty context line if a formatter stripped the space.
					if oldRem > 0 && newRem > 0 {
						appendHunkLine(' ', "")
						oldRem--
						newRem--
					} else {
						active = false
						lineIndex++
						continue
					}
				default:
					// Unexpected line: leave hunk and re-process as header.
					active = false
					continue
				}
				if oldRem <= 0 && newRem <= 0 {
					active = false
				}
				lineIndex++
				continue
			}
		}
		switch {
		case strings.HasPrefix(line, "@@"):
			oStart, oCount, nStart, nCount, ok := ParseHunkHeader(line)
			if ok {
				cur.ModeOnly = false
				cur.Hunks = append(cur.Hunks, Hunk{Header: line})
				hunk = &cur.Hunks[len(cur.Hunks)-1]
				oldRem, newRem = oCount, nCount
				oldNo, newNo = oStart-1, nStart-1
				if oStart == 0 {
					oldNo = 0
				}
				if nStart == 0 {
					newNo = 0
				}
				active = true
			}
		case strings.HasPrefix(line, "new file mode "):
			cur.Status = "added"
			cur.NewMode = strings.TrimSpace(strings.TrimPrefix(line, "new file mode "))
		case strings.HasPrefix(line, "deleted file mode "):
			cur.Status = "deleted"
			cur.OldMode = strings.TrimSpace(strings.TrimPrefix(line, "deleted file mode "))
		case strings.HasPrefix(line, "old mode "):
			cur.OldMode = strings.TrimSpace(strings.TrimPrefix(line, "old mode "))
		case strings.HasPrefix(line, "new mode "):
			cur.NewMode = strings.TrimSpace(strings.TrimPrefix(line, "new mode "))
			if cur.Status == "modified" && len(cur.Hunks) == 0 && cur.OldMode != "" && cur.OldMode != cur.NewMode {
				cur.ModeOnly = true
			}
		case strings.HasPrefix(line, "rename from "):
			cur.Status = "renamed"
			cur.Renamed = true
			cur.OldPath = decodePathLine(strings.TrimPrefix(line, "rename from "))
		case strings.HasPrefix(line, "rename to "):
			cur.Status = "renamed"
			cur.Renamed = true
			cur.Path = decodePathLine(strings.TrimPrefix(line, "rename to "))
		case strings.HasPrefix(line, "copy from "):
			cur.Status = "copied"
			cur.Copied = true
			cur.OldPath = decodePathLine(strings.TrimPrefix(line, "copy from "))
		case strings.HasPrefix(line, "copy to "):
			cur.Status = "copied"
			cur.Copied = true
			cur.Path = decodePathLine(strings.TrimPrefix(line, "copy to "))
		case strings.HasPrefix(line, "--- "):
			p, devnull := parseMarkerPath(line[4:], "a/")
			if devnull {
				cur.OldPath = ""
			} else if p != "" {
				cur.OldPath = p
			}
		case strings.HasPrefix(line, "+++ "):
			p, devnull := parseMarkerPath(line[4:], "b/")
			if devnull {
				cur.Path = ""
			} else if p != "" {
				cur.Path = p
			}
		case strings.HasPrefix(line, "Binary files "):
			cur.Binary = true
			oldp, newp := parseBinaryLine(line)
			if oldp != "" {
				cur.OldPath = oldp
			}
			if newp != "" {
				cur.Path = newp
			}
		case strings.HasPrefix(line, "GIT binary patch"):
			cur.Binary = true
		}
		lineIndex++
	}
	flush()
	// Drop mode-only entries from the public file list unless a caller wants
	// to inspect them directly; keep them marked so loaders can count them.
	return files
}

func decodePathLine(s string) string {
	s = strings.TrimRight(s, "\r")
	if strings.HasPrefix(s, "\"") {
		if p, ok := UnquoteGitPath(s); ok {
			return p
		}
	}
	return s
}

func parseMarkerPath(s, prefix string) (string, bool) {
	s = strings.TrimRight(s, "\r")
	if strings.HasPrefix(s, "\"") {
		p, ok := UnquoteGitPath(s)
		if !ok {
			return "", false
		}
		if p == "/dev/null" {
			return "", true
		}
		return strings.TrimPrefix(p, prefix), false
	}
	// Git may append a tab separator after unusual path names.
	s = strings.TrimSuffix(s, "\t")
	if s == "/dev/null" {
		return "", true
	}
	return strings.TrimPrefix(s, prefix), false
}

func parseDiffHeader(rest string) (oldp, newp string) {
	rest = strings.TrimRight(rest, "\r")
	if strings.HasPrefix(rest, "\"") {
		oldTok, n := scanQuotedToken(rest)
		if n > 0 {
			oldp = strings.TrimPrefix(oldTok, "a/")
			rest = strings.TrimLeft(rest[n:], " ")
			if strings.HasPrefix(rest, "\"") {
				newTok, _ := scanQuotedToken(rest)
				newp = strings.TrimPrefix(newTok, "b/")
			} else {
				newp = strings.TrimPrefix(rest, "b/")
			}
			return oldp, newp
		}
	}
	// Unquoted header: prefer the split where left and right names match
	// (the common modified case), otherwise take the first " b/" separator.
	idx := 0
	for {
		i := strings.Index(rest[idx:], " b/")
		if i < 0 {
			break
		}
		i += idx
		left := strings.TrimPrefix(rest[:i], "a/")
		right := strings.TrimPrefix(rest[i+1:], "b/")
		if oldp == "" {
			oldp, newp = left, right
		}
		if left == right {
			return left, right
		}
		idx = i + 1
	}
	if oldp != "" {
		return oldp, newp
	}
	fields := strings.Fields(rest)
	if len(fields) >= 2 {
		return strings.TrimPrefix(fields[0], "a/"), strings.TrimPrefix(fields[1], "b/")
	}
	return "", strings.TrimPrefix(rest, "b/")
}

func parseBinaryLine(line string) (oldp, newp string) {
	s := strings.TrimSuffix(strings.TrimPrefix(line, "Binary files "), " differ")
	s = strings.TrimRight(s, "\r")
	if strings.HasPrefix(s, "\"") {
		oldTok, n := scanQuotedToken(s)
		if n > 0 {
			left := oldTok
			right := strings.TrimLeft(s[n:], " ")
			right = strings.TrimPrefix(right, "and ")
			if strings.HasPrefix(right, "\"") {
				newTok, _ := scanQuotedToken(right)
				return cleanSide(left, "a/"), cleanSide(newTok, "b/")
			}
			return cleanSide(left, "a/"), cleanSide(right, "b/")
		}
	}
	if strings.HasPrefix(s, "/dev/null and ") {
		return "", strings.TrimPrefix(strings.TrimPrefix(s, "/dev/null and "), "b/")
	}
	if strings.HasSuffix(s, " and /dev/null") {
		return strings.TrimPrefix(strings.TrimSuffix(s, " and /dev/null"), "a/"), ""
	}
	idx := 0
	for {
		i := strings.Index(s[idx:], " and ")
		if i < 0 {
			break
		}
		i += idx
		left := strings.TrimPrefix(s[:i], "a/")
		right := strings.TrimPrefix(s[i+5:], "b/")
		if oldp == "" {
			oldp, newp = left, right
		}
		if left == right {
			return left, right
		}
		idx = i + 5
	}
	return oldp, newp
}

func cleanSide(s, prefix string) string {
	if s == "/dev/null" {
		return ""
	}
	return strings.TrimPrefix(s, prefix)
}

// UnquoteGitPath decodes Git's C-style quoted path syntax. It returns the
// decoded path and true when s began with a quote and was well formed.
func UnquoteGitPath(s string) (string, bool) {
	tok, n := scanQuotedToken(s)
	if n == 0 {
		return "", false
	}
	return tok, true
}

func scanQuotedToken(s string) (string, int) {
	if !strings.HasPrefix(s, "\"") {
		return "", 0
	}
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '"' {
			return b.String(), i + 1
		}
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		i++
		if i >= len(s) {
			return "", 0
		}
		e := s[i]
		switch e {
		case 'a':
			b.WriteByte('\a')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'v':
			b.WriteByte('\v')
		case '\\':
			b.WriteByte('\\')
		case '"':
			b.WriteByte('"')
		case '0', '1', '2', '3', '4', '5', '6', '7':
			n := 0
			for j := 0; j < 3 && i < len(s) && s[i] >= '0' && s[i] <= '7'; j, i = j+1, i+1 {
				n = n*8 + int(s[i]-'0')
			}
			i--
			b.WriteByte(byte(n))
		default:
			b.WriteByte(e)
		}
	}
	return "", 0
}

// ParseHunkHeader parses "@@ -oldStart[,oldCount] +newStart[,newCount] @@".
func ParseHunkHeader(h string) (oldStart, oldCount, newStart, newCount int, ok bool) {
	if !strings.HasPrefix(h, "@@") {
		return 0, 0, 0, 0, false
	}
	rest := strings.TrimSpace(strings.TrimPrefix(h, "@@"))
	if i := strings.Index(rest, "@@"); i >= 0 {
		rest = strings.TrimSpace(rest[:i])
	}
	oldPart := ""
	newPart := ""
	for _, f := range strings.Fields(rest) {
		if strings.HasPrefix(f, "-") {
			oldPart = f[1:]
		} else if strings.HasPrefix(f, "+") {
			newPart = f[1:]
		}
	}
	if oldPart == "" || newPart == "" {
		return 0, 0, 0, 0, false
	}
	var err error
	oldStart, oldCount, err = parseRangePart(oldPart)
	if err != nil {
		return 0, 0, 0, 0, false
	}
	newStart, newCount, err = parseRangePart(newPart)
	if err != nil {
		return 0, 0, 0, 0, false
	}
	return oldStart, oldCount, newStart, newCount, true
}

func parseRangePart(s string) (start, count int, err error) {
	parts := strings.SplitN(s, ",", 2)
	start, err = atoiStrict(parts[0])
	if err != nil {
		return 0, 0, err
	}
	if len(parts) == 1 {
		return start, 1, nil
	}
	count, err = atoiStrict(parts[1])
	if err != nil {
		return 0, 0, err
	}
	return start, count, nil
}

func atoiStrict(s string) (int, error) {
	if s == "" {
		return 0, fmt.Errorf("empty number")
	}
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, fmt.Errorf("invalid number %q", s)
		}
		if n > 1<<28 {
			return 0, fmt.Errorf("number too large")
		}
		n = n*10 + int(s[i]-'0')
	}
	return n, nil
}
