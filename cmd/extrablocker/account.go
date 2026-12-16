package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"extrablocker/accounts"
)

// cmdAccount is the part of the app's wizard on Linux that needs an administrator. The
// password comes on standard input, since other programs can read the arguments.
//
//	account create <user> <name>
//	account password <user>
//	account standard <user> <the administrator who stays>
func cmdAccount(a args) error {
	err := changeAccount(a)
	var rule *accounts.RuleError
	if errors.As(err, &rule) {
		return errors.New(T("cli.account.rule", "rule", rule.Rule))
	}
	return err
}

func changeAccount(a args) error {
	if runtime.GOOS != "linux" {
		return errors.New(T("cli.err.unknownCommand", "command", "account"))
	}
	if err := needAdmin("", "account"); err != nil {
		return err
	}
	password := func() string {
		data, _ := io.ReadAll(io.LimitReader(os.Stdin, 4096))
		return strings.TrimSuffix(string(data), "\n")
	}
	switch what := a.arg(1); {
	case what == "create" && len(a.pos) == 4:
		return accounts.Create(a.arg(2), a.arg(3), password())
	case what == "password" && len(a.pos) == 3:
		return accounts.SetPassword(a.arg(2), password())
	case what == "standard" && len(a.pos) == 4:
		left, err := accounts.MakeStandard(a.arg(2), a.arg(3))
		if err != nil {
			return err
		}
		data, _ := json.Marshal(left)
		fmt.Println(string(data))
		return nil
	}
	return errors.New(T("cli.err.unknownCommand", "command", "account"))
}
