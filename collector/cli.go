package collector

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

const usage = `Usage: plainbase-collect [--dry-run] [--output PATH]
  --dry-run      Print embedded checks without connecting.
  --output PATH  Write to a local file instead of stdout.

Connection settings come from the standard PostgreSQL environment.
`

func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("plainbase-collect", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dry := flags.Bool("dry-run", false, "")
	output := flags.String("output", "", "")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		if _, err := io.WriteString(stdout, usage); err != nil {
			return outputError(stderr)
		}
		return 0
	} else if err != nil || flags.NArg() != 0 {
		fmt.Fprintln(stderr, "invalid arguments; see --help")
		return 2
	}
	if *dry {
		if *output != "" {
			fmt.Fprintln(stderr, "--dry-run does not accept --output")
			return 2
		}
		if err := dryRun(stdout); err != nil {
			return outputError(stderr)
		}
		return 0
	}

	conn, unavailable := connect(ctx)
	if unavailable != nil && *output != "" {
		fmt.Fprintln(stderr, unavailable)
		return 1
	}
	if conn != nil {
		defer func() {
			cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_ = conn.Close(cleanup)
		}()
	}
	measurement := collect(ctx, conn, unavailable, checks)
	write := func(w io.Writer) error {
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		return encoder.Encode(measurement)
	}
	var err error
	if *output != "" {
		err = writeReport(*output, write)
	} else {
		err = write(stdout)
	}
	if err != nil {
		return outputError(stderr)
	}
	if unavailable != nil {
		fmt.Fprintln(stderr, unavailable)
		return 1
	}
	return 0
}

func writeReport(path string, write func(io.Writer) error) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".plainbase-report-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())

	err = file.Chmod(0600)
	if err == nil {
		err = write(file)
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}

func outputError(stderr io.Writer) int {
	fmt.Fprintln(stderr, "could not write collector output")
	return 1
}
