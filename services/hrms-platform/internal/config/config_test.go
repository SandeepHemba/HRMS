package config

import (
	"strings"
	"testing"

	shared "github.com/SandeepHemba/HRMS/shared/config"
)

func valid() *shared.Config {
	return &shared.Config{
		NATS: shared.NATS{URL: "nats://nats:4222", StreamName: "HRMS", Subjects: []string{"hrms.>"}},
		SMTP: shared.SMTP{Host: "smtp.example.com", Port: 587, From: "HRMS <no-reply@example.com>"},
	}
}

func TestLoadAppliesProductionDefaults(t *testing.T) {
	c, err := Load(valid())
	if err != nil {
		t.Fatal(err)
	}
	if c.Relay.Batch != 50 || c.Relay.MaxAttempts != 10 || c.Relay.Interval.Seconds() != 1 || c.Housekeeping.Interval.Hours() != 1 || c.Housekeeping.OutboxRetention.Hours() != 168 {
		t.Fatalf("defaults changed: %+v", c)
	}
}

func TestSMTPIsOptional(t *testing.T) {
	sc := valid()
	sc.SMTP = shared.SMTP{}
	if _, err := Load(sc); err != nil {
		t.Fatalf("no SMTP host means mail is logged and dropped, not a startup error: %v", err)
	}
}

func TestValidateReportsEveryProblem(t *testing.T) {
	sc := valid()
	sc.NATS = shared.NATS{URL: "", StreamName: "", Subjects: nil}
	sc.SMTP = shared.SMTP{Host: "h", Port: 70000, From: "not an address"}
	_, err := Load(sc)
	if err == nil {
		t.Fatal("expected errors")
	}
	for _, want := range []string{"NATS_URL", "stream name", "NATS_SUBJECTS", "SMTP_PORT", "SMTP_FROM"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
}

func TestTunablesMustBePositive(t *testing.T) {
	c := &Config{Shared: valid()}
	err := c.Validate()
	for _, want := range []string{"relay batch", "max attempts", "relay interval", "housekeeping interval", "retention"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("zero value must be rejected (%s): %v", want, err)
		}
	}
	if _, err := Load(nil); err == nil {
		t.Error("nil shared config must be rejected")
	}
}
