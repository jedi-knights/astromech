package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/jedi-knights/astromech/internal/crontab"
)

// convertUsage is the usage line for `astromech convert`.
const convertUsage = "usage: astromech convert [-system] [-service NAME] CRONTAB"

// runConvert implements `astromech convert`: read a classic crontab and
// print the equivalent astromech YAML. Nothing is printed on error, so the
// output can be redirected straight into a config file.
func runConvert(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("astromech convert", flag.ContinueOnError)
	system := fs.Bool("system", false, "read the /etc/crontab and /etc/cron.d format, which has a user field after the schedule")
	service := fs.String("service", "astromech", "service name for the converted config")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil // -h / -help: usage already printed to stderr.
		}
		return err
	}
	if fs.NArg() != 1 {
		return errors.New(convertUsage)
	}
	path := fs.Arg(0)

	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("convert: %w", err)
	}
	defer func() { _ = f.Close() }() // Read-only file; a close error can't lose data.

	res, err := crontab.Convert(f, crontab.Options{Service: *service, System: *system})
	if err != nil {
		return fmt.Errorf("convert %s: %w", path, err)
	}
	out, err := crontab.Render(res, path)
	if err != nil {
		return fmt.Errorf("convert %s: %w", path, err)
	}
	_, err = stdout.Write(out)
	return err
}
