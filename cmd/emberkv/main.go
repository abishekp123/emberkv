package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/abishekp123/emberkv"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// Return an exit code so cleanup runs before main calls os.Exit.
func run(args []string, stdout, stderr io.Writer) (exitCode int) {
	flags := flag.NewFlagSet("emberkv", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("dir", "", "database directory")
	cmd := flags.String("cmd", "", "set|get|delete|compact")
	key := flags.String("key", "", "key")
	value := flags.String("value", "", "value")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *dir == "" {
		fmt.Fprintln(stderr, "-dir is required")
		return 2
	}
	switch *cmd {
	case "set", "get", "delete":
		if *key == "" {
			fmt.Fprintf(stderr, "-key is required for %s\n", *cmd)
			return 2
		}
	case "compact":
	default:
		fmt.Fprintln(stderr, "usage: emberkv -dir DIR -cmd {set|get|delete|compact} [-key KEY] [-value VALUE]")
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "unexpected positional arguments")
		return 2
	}
	db, err := emberkv.Open(*dir)
	if err != nil {
		fmt.Fprintf(stderr, "open: %v\n", err)
		return 1
	}
	defer func() {
		if err := db.Close(); err != nil {
			fmt.Fprintf(stderr, "close: %v\n", err)
			exitCode = 1
		}
	}()
	switch *cmd {
	case "set":
		err = db.Set([]byte(*key), []byte(*value))
	case "get":
		var value []byte
		var ok bool
		value, ok, err = db.Get([]byte(*key))
		if err == nil {
			if ok {
				_, err = fmt.Fprintln(stdout, string(value))
			} else {
				_, err = fmt.Fprintln(stdout, "<missing>")
			}
		}
	case "delete":
		err = db.Delete([]byte(*key))
	case "compact":
		err = db.Compact()
	}
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", *cmd, err)
		return 1
	}
	return 0
}
