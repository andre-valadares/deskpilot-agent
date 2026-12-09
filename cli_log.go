package main

// `deskpilot-agent log [-n N] [-f]`: mostra o log em arquivo sem precisar
// lembrar o caminho. Comum a todos os sistemas (só lê arquivo).

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"
)

const (
	logDefaultLines = 30
	logTailMaxBytes = 1 << 20 // lê no máximo o último 1 MB para achar as N linhas
	logFollowEvery  = 500 * time.Millisecond
)

func cliLog(args []string, w io.Writer) error {
	fs := flag.NewFlagSet("log", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	n := fs.Int("n", logDefaultLines, "linhas")
	follow := fs.Bool("f", false, "acompanhar")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 || *n < 1 {
		return errors.New("uso: deskpilot-agent log [-n N] [-f]")
	}

	cfg, err := cliLoadConfig()
	if err != nil {
		return err
	}
	if !cfg.Debug {
		return errors.New("log em arquivo desligado — ative com: deskpilot-agent debug on")
	}

	path := logPath()
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("abrir %s: %w", path, err)
	}
	defer f.Close()

	offset, err := writeTail(f, *n, w)
	if err != nil {
		return err
	}
	if !*follow {
		return nil
	}
	// Sem canal de parada: Ctrl+C encerra o processo.
	return followLog(path, offset, w, nil, logFollowEvery)
}

// writeTail escreve as últimas n linhas e devolve o tamanho lido (de onde o
// -f continua).
func writeTail(f *os.File, n int, w io.Writer) (int64, error) {
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	size := st.Size()
	start := size - logTailMaxBytes
	if start < 0 {
		start = 0
	}
	buf := make([]byte, size-start)
	if _, err := f.ReadAt(buf, start); err != nil && err != io.EOF {
		return 0, err
	}
	_, err = w.Write(lastLines(buf, n))
	return size, err
}

// lastLines devolve as últimas n linhas de buf (ignora a quebra final).
func lastLines(buf []byte, n int) []byte {
	end := len(buf)
	if end > 0 && buf[end-1] == '\n' {
		end--
	}
	i := end
	for count := 0; i > 0; {
		j := bytes.LastIndexByte(buf[:i], '\n')
		if count++; count == n || j < 0 {
			if j >= 0 {
				i = j + 1
			} else {
				i = 0
			}
			break
		}
		i = j
	}
	return buf[i:]
}

// followLog escreve o que for acrescentado ao arquivo a partir de offset.
// Se o arquivo encolher (recriado na reinstalação), recomeça do início.
// stop == nil roda até o processo ser encerrado.
func followLog(path string, offset int64, w io.Writer, stop <-chan struct{}, every time.Duration) error {
	for {
		select {
		case <-stop:
			return nil
		case <-time.After(every):
		}
		st, err := os.Stat(path)
		if err != nil {
			continue // arquivo sumiu momentaneamente (reinstalação)
		}
		if st.Size() < offset {
			offset = 0
		}
		if st.Size() == offset {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		buf := make([]byte, st.Size()-offset)
		read, _ := f.ReadAt(buf, offset)
		f.Close()
		if _, err := w.Write(buf[:read]); err != nil {
			return err
		}
		offset += int64(read)
	}
}
