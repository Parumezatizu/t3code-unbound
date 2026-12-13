package llm

import (
	"bufio"
	"io"
	"strings"
)

// readSSEStream parses Server-Sent Events with a 16 MiB line buffer so large tool outputs or encrypted reasoning blocks never truncate.
func readSSEStream(r io.Reader, onEvent func(eventType, data string) error) error {
	sc := bufio.NewScanner(r)
	buf := make([]byte, 64*1024)
	sc.Buffer(buf, 16*1024*1024)

	var curEvent string
	var dataLines []string

	flush := func() error {
		if len(dataLines) == 0 && curEvent == "" {
			return nil
		}
		joined := strings.Join(dataLines, "\n")
		ev := curEvent
		curEvent = ""
		dataLines = dataLines[:0]
		if joined == "" {
			return nil
		}
		return onEvent(ev, joined)
	}

	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" {
			if err := flush(); err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "event:") {
			curEvent = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if strings.HasPrefix(line, "data:") {
			d := strings.TrimPrefix(line, "data:")
			if strings.HasPrefix(d, " ") {
				d = d[1:]
			}
			dataLines = append(dataLines, d)
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return flush()
}
