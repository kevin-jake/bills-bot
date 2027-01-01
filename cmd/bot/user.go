package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/kevin-jake/bills-bot/internal/config"
	"github.com/kevin-jake/bills-bot/internal/tracker"
)

// runCommand runs what was asked for on the command line instead of the server. The one
// command is "user <name>", which creates an account or replaces its password.
func runCommand(args []string, in io.Reader, out io.Writer) error {
	if len(args) != 2 || args[0] != "user" {
		return errors.New("usage: bot user <name>, with the password on standard input")
	}

	path, err := config.DBPath()
	if err != nil {
		return err
	}
	db, err := openDatabase(path)
	if err != nil {
		return err
	}

	fmt.Fprint(out, "Password (it shows as you type): ")
	password, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && err != io.EOF {
		return fmt.Errorf("read password: %w", err)
	}
	fmt.Fprintln(out)

	created, err := tracker.New(db).SetPassword(args[1], strings.TrimRight(password, "\r\n"))
	switch {
	case err != nil:
		return err
	case created:
		fmt.Fprintf(out, "Created %s.\n", args[1])
	default:
		fmt.Fprintf(out, "Replaced the password of %s and signed them out everywhere.\n", args[1])
	}
	return nil
}
