package crontab_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jedi-knights/astromech/internal/config"
	"github.com/jedi-knights/astromech/internal/crontab"
)

func TestConvert_UserCrontab(t *testing.T) {
	// Arrange — the shapes a real user crontab mixes together.
	in := `# backups and reports
MAILTO=ops@example.com
PATH=/usr/local/bin:/usr/bin:/bin
GREETING = "hello world"

30 2 * * * pg_dump mydb | gzip > /backups/db-$(date +\%F).gz
@daily /usr/local/bin/report --format csv
SHELL=/bin/bash
CRON_TZ=America/New_York
*/15 9-17 * * 1-5 /usr/local/bin/report --hourly
@reboot pg_dump --schema-only mydb > /tmp/schema.sql
`

	// Act
	res, err := crontab.Convert(strings.NewReader(in), crontab.Options{Service: "converted"})

	// Assert
	if err != nil {
		t.Fatalf("Convert err = %v", err)
	}
	if res.Config.Service != "converted" {
		t.Errorf("service = %q, want converted", res.Config.Service)
	}
	baseEnv := map[string]string{"PATH": "/usr/local/bin:/usr/bin:/bin", "GREETING": "hello world"}
	want := []config.JobConfig{
		{Name: "pg_dump", Schedule: "30 2 * * *", Env: baseEnv,
			Command: []string{"/bin/sh", "-c", "pg_dump mydb | gzip > /backups/db-$(date +%F).gz"}},
		{Name: "report", Schedule: "@daily", Env: baseEnv,
			Command: []string{"/bin/sh", "-c", "/usr/local/bin/report --format csv"}},
		{Name: "report-2", Schedule: "*/15 9-17 * * 1-5", Env: baseEnv, Timezone: "America/New_York",
			Command: []string{"/bin/bash", "-c", "/usr/local/bin/report --hourly"}},
		{Name: "pg_dump-2", Schedule: "@reboot", Env: baseEnv, Timezone: "America/New_York",
			Command: []string{"/bin/bash", "-c", "pg_dump --schema-only mydb > /tmp/schema.sql"}},
	}
	if !reflect.DeepEqual(res.Config.Jobs, want) {
		t.Errorf("jobs =\n%+v\nwant\n%+v", res.Config.Jobs, want)
	}
	if !containsSubstring(res.Notes, "MAILTO") {
		t.Errorf("notes = %q, want one explaining MAILTO is dropped", res.Notes)
	}
}

func TestConvert_SystemCrontabDropsUserField(t *testing.T) {
	// Arrange — /etc/crontab and /etc/cron.d add a user field after the schedule.
	in := "17 * * * * root cd / && run-parts --report /etc/cron.hourly\n@weekly www-data /usr/bin/cleanup\n"

	// Act
	res, err := crontab.Convert(strings.NewReader(in), crontab.Options{Service: "s", System: true})

	// Assert
	if err != nil {
		t.Fatalf("Convert err = %v", err)
	}
	gotCmds := [][]string{res.Config.Jobs[0].Command, res.Config.Jobs[1].Command}
	wantCmds := [][]string{
		{"/bin/sh", "-c", "cd / && run-parts --report /etc/cron.hourly"},
		{"/bin/sh", "-c", "/usr/bin/cleanup"},
	}
	if !reflect.DeepEqual(gotCmds, wantCmds) {
		t.Errorf("commands = %q, want %q", gotCmds, wantCmds)
	}
	if !containsSubstring(res.Notes, "line 1") || !containsSubstring(res.Notes, `"root"`) ||
		!containsSubstring(res.Notes, "line 2") || !containsSubstring(res.Notes, `"www-data"`) {
		t.Errorf("notes = %q, want one per line naming the dropped user", res.Notes)
	}
}

func TestConvert_Errors(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		system  bool
		wantErr []string
	}{
		{"unescaped percent", "# c\n0 1 * * * mail -s hi ops%body text\n", false, []string{"line 2", "%"}},
		{"bad schedule", "0 25 * * * /bin/true\n", false, []string{"line 1", "hour"}},
		{"missing command", "0 1 * * *\n", false, []string{"line 1", "command"}},
		{"system line missing user", "0 1 * * * \n", true, []string{"line 1"}},
		{"unknown keyword", "@fortnightly /bin/true\n", false, []string{"line 1", "@fortnightly"}},
		{"no jobs", "# only comments\nPATH=/bin\n", false, []string{"no jobs"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			_, err := crontab.Convert(strings.NewReader(tc.in), crontab.Options{Service: "s", System: tc.system})

			// Assert
			if err == nil {
				t.Fatalf("Convert err = nil, want error containing %q", tc.wantErr)
			}
			for _, want := range tc.wantErr {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("err = %q, want it to contain %q", err, want)
				}
			}
		})
	}
}

func TestRender_IsLoadableYAMLWithNotes(t *testing.T) {
	// Arrange
	res, err := crontab.Convert(strings.NewReader("MAILTO=a@b.c\n*/5 * * * * echo 'hi'\n"), crontab.Options{Service: "svc"})
	if err != nil {
		t.Fatalf("Convert err = %v", err)
	}

	// Act
	out, err := crontab.Render(res, "/etc/crontab")

	// Assert
	if err != nil {
		t.Fatalf("Render err = %v", err)
	}
	text := string(out)
	for _, want := range []string{"# Converted from /etc/crontab", "# line 1: MAILTO", `command: [/bin/sh, -c, echo 'hi']`} {
		if !strings.Contains(text, want) {
			t.Errorf("output missing %q:\n%s", want, text)
		}
	}
	c, err := config.Parse(out)
	if err != nil {
		t.Fatalf("rendered YAML does not load: %v\n%s", err, text)
	}
	if len(c.Jobs) != 1 || c.Jobs[0].Command[2] != "echo 'hi'" {
		t.Errorf("round trip jobs = %+v", c.Jobs)
	}
}

func containsSubstring(items []string, sub string) bool {
	for _, s := range items {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func TestConvert_NamesUseTheRealProgram(t *testing.T) {
	// Arrange — crontab lines often start with shell plumbing; the job name
	// should come from the program that does the work.
	in := `17 * * * * cd / && run-parts --report /etc/cron.hourly
25 6 * * * test -x /usr/sbin/anacron || ( cd / && run-parts --report /etc/cron.daily )
0 3 * * * nice -n 10 ionice -c3 /usr/bin/pg_dump mydb > /tmp/db.sql
0 4 * * * LANG=C /usr/local/bin/rotate-logs --all
0 5 * * * echo done
0 6 * * * cd /tmp
`

	// Act
	res, err := crontab.Convert(strings.NewReader(in), crontab.Options{Service: "s"})

	// Assert
	if err != nil {
		t.Fatalf("Convert err = %v", err)
	}
	var got []string
	for _, j := range res.Config.Jobs {
		got = append(got, j.Name)
	}
	want := []string{"run-parts", "run-parts-2", "pg_dump", "rotate-logs", "echo", "cd"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("names = %q, want %q", got, want)
	}
}
