package broadcast

import (
	"bytes"
	"io"
	"strconv"
	"strings"
)

// lineBreaks turns every SSE line ending (CRLF, CR, LF) into LF.
var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// WriteEvent writes m as one server-sent event frame in a single Write: its
// id, event, one data line per line of Data and a blank line. An empty Data
// still writes one empty data line, since browsers drop events with an
// empty data buffer. m.Event must not contain CR or LF (Send and SendTx
// reject such events).
func WriteEvent(w io.Writer, m Message) error {
	var b bytes.Buffer
	b.WriteString("id: ")
	b.WriteString(strconv.FormatInt(m.ID, 10))
	b.WriteString("\nevent: ")
	b.WriteString(m.Event)
	b.WriteByte('\n')
	for line := range strings.SplitSeq(lineBreaks.Replace(m.Data), "\n") {
		b.WriteString("data: ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
	_, err := w.Write(b.Bytes())
	return err
}

// WriteComment writes a comment frame, ": text" and a blank line, which
// clients ignore. text must not contain CR or LF.
func WriteComment(w io.Writer, text string) error {
	_, err := io.WriteString(w, ": "+text+"\n\n")
	return err
}
