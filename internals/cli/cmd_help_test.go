// Copyright (c) 2022 Canonical Ltd
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU General Public License version 3 as
// published by the Free Software Foundation.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU General Public License for more details.
//
// You should have received a copy of the GNU General Public License
// along with this program.  If not, see <http://www.gnu.org/licenses/>.

package cli_test

import (
	. "gopkg.in/check.v1"

	"github.com/holmanb/devserver/internals/cli"
)

func (s *DevserverSuite) TestHelpCommand(c *C) {
	restore := fakeArgs("devserver", "help")
	defer restore()

	err := cli.RunMain()
	c.Assert(err, Equals, nil)
	c.Check(s.Stdout(), Matches, "(?s)Devserver lets you build source and run tests.*Commands can be classified as follows.*")
	c.Check(s.Stderr(), Equals, "")
}

func (s *DevserverSuite) TestHelpAll(c *C) {
	restore := fakeArgs("devserver", "help", "--all")
	defer restore()

	err := cli.RunMain()
	c.Assert(err, Equals, nil)
	c.Check(s.Stdout(), Matches, "(?s)Devserver lets you build source and run tests.*run.*help.*version.*changes.*snapcraft.*spread.*")
	c.Check(s.Stderr(), Equals, "")
}

func (s *DevserverSuite) TestHelpAllWithCommand(c *C) {
	restore := fakeArgs("devserver", "help", "help", "--all")
	defer restore()

	err := cli.RunMain()
	c.Assert(err, ErrorMatches, `help accepts a command, or '--all', but not both`)
	c.Check(s.Stdout(), Equals, "")
	c.Check(s.Stderr(), Equals, "")
}

func (s *DevserverSuite) TestHelpMan(c *C) {
	restore := fakeArgs("devserver", "help", "--man")
	defer restore()

	err := cli.RunMain()
	c.Assert(err, Equals, nil)
	c.Check(s.Stdout(), Matches, `(?s)\.TH devserver 8.*\.SH NAME.*devserver \\- Build and test daemon.*`)
	c.Check(s.Stderr(), Equals, "")
}

func (s *DevserverSuite) TestHelpOption(c *C) {
	restore := fakeArgs("devserver", "--help")
	defer restore()

	err := cli.RunMain()
	c.Assert(err, Equals, nil)
	c.Check(s.Stdout(), Matches, "(?s)Devserver lets you build source and run tests.*Commands can be classified as follows.*")
	c.Check(s.Stderr(), Equals, "")
}

func (s *DevserverSuite) TestHelpWithCommand(c *C) {
	restore := fakeArgs("devserver", "help", "help")
	defer restore()

	err := cli.RunMain()
	c.Assert(err, Equals, nil)
	c.Check(s.Stdout(), Matches, "(?s)Usage.*devserver help.*The help command.*help command options.*")
	c.Check(s.Stderr(), Equals, "")
}

func (s *DevserverSuite) TestHelpWithUnknownCommand(c *C) {
	restore := fakeArgs("devserver", "help", "dachshund")
	defer restore()

	err := cli.RunMain()
	c.Assert(err, ErrorMatches, `unknown command "dachshund", see 'devserver help'`)
	c.Check(s.Stdout(), Equals, "")
	c.Check(s.Stderr(), Equals, "")
}

func (s *DevserverSuite) TestHelpWithUnknownSubcommand(c *C) {
	restore := fakeArgs("devserver", "help", "changes", "dachshund")
	defer restore()

	err := cli.RunMain()
	c.Assert(err, ErrorMatches, `unknown command "dachshund", see 'devserver help changes'`)
	c.Check(s.Stdout(), Equals, "")
	c.Check(s.Stderr(), Equals, "")
}

func (s *DevserverSuite) TestCommandWithHelpOption(c *C) {
	restore := fakeArgs("devserver", "help", "--help")
	defer restore()

	err := cli.RunMain()
	c.Assert(err, Equals, nil)
	c.Check(s.Stdout(), Matches, "(?s)Usage.*devserver help.*The help command.*help command options.*")
	c.Check(s.Stderr(), Equals, "")
}

func (s *DevserverSuite) TestAddHelpCategory(c *C) {
	restore := fakeArgs("devserver")
	defer restore()

	cli.HelpCategories = append(cli.HelpCategories, cli.HelpCategory{
		Label:       "Test category",
		Description: "Test description",
		Commands:    []string{"run", "tasks"},
	})

	err := cli.RunMain()
	c.Assert(err, Equals, nil)

	c.Check(s.Stdout(), Matches, "(?s).*Test category: run, tasks\n.*")
	c.Check(s.Stderr(), Equals, "")
}
