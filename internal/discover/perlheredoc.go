package discover

import "strings"

// angleStep reads "<": a heredoc or a <...> read or glob where perl
// expects a term, a comparison or shift where it expects an operator.
func angleStep(st plState, line string, globs []int32, i int, out []plThread) ([]plThread, bool) {
	term, op := expects(st.after)
	read := false
	if term {
		doc, end, found := heredoc(st, line, i)
		if found && end < 0 {
			return out, false
		}
		if !found {
			doc.after, end = plValue, int(globs[i+1])
		}
		if read = end > 0; read {
			out = append(out, plThread{doc, end})
		}
	}
	if op || !read {
		j := i + 1
		if j < len(line) && line[j] == '<' {
			j++ // a shift: no heredoc or read follows
		}
		st.after = plTerm
		out = append(out, plThread{st, j})
	}
	return out, true
}

// heredoc reads "<<NAME", "<<~NAME", "<<\NAME" or a quoted name at
// line[i]. It reports found with end -1 past maxPerlHeredocs or
// maxPerlDocBytes.
func heredoc(st plState, line string, i int) (plState, int, bool) {
	if !strings.HasPrefix(line[i:], "<<") {
		return st, 0, false
	}
	k, flag := i+2, byte('=')
	if k < len(line) && line[k] == '~' {
		k, flag = k+1, '~'
	}
	name, end := "", 0
	q := skipPerlBlanks(line, k)
	switch {
	case q < len(line) && strings.IndexByte("\"'`", line[q]) >= 0: // `EOF` runs its body as a command (#613 T7)
		n := strings.IndexByte(line[q+1:min(len(line), q+2+maxPerlDocBytes)], line[q])
		switch {
		case n < 0 && len(line) > q+1+maxPerlDocBytes:
			return st, -1, true // too long a name, or none: no long scans
		case n < 0:
			return st, 0, false
		}
		name, end = line[q+1:q+1+n], q+2+n
		if strings.IndexByte(name, '\\') >= 0 {
			return st, -1, true // perl unescapes the name; not followed (#613)
		}
	case k < len(line) && line[k] == '\\' && k+1 < len(line) && isPerlIdentStart(line[k+1]):
		k++
		fallthrough
	case k < len(line) && isPerlIdentStart(line[k]):
		end = k
		for end < len(line) && isPerlWordByte(line[end]) {
			end++
		}
		name = line[k:end]
	default:
		return st, 0, false
	}
	if strings.Count(st.docs, "\n") >= maxPerlHeredocs || len(name) > maxPerlDocBytes {
		return st, -1, true
	}
	st.docs += string(flag) + name + "\n"
	st.after = plValue
	return st, end, true
}

// globEnds returns, for each i, the end of a "<...>" read or glob whose
// body starts at line[i], or 0 when no ">" closes it on this line, so
// perl cannot read it as one. One pass from the end keeps each lookup
// constant: a backslash escapes the next byte.
func globEnds(line string) []int32 {
	if strings.IndexByte(line, '<') < 0 {
		return nil
	}
	ends := make([]int32, len(line)+2)
	for j := len(line) - 1; j >= 0; j-- {
		switch line[j] {
		case '\\':
			ends[j] = ends[min(j+2, len(line))]
		case '>':
			ends[j] = int32(j + 1) //nolint:gosec // G115: a line is at most redact.MaxFileBytes
		default:
			ends[j] = ends[j+1]
		}
	}
	return ends
}
