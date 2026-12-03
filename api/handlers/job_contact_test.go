package handlers

import (
	"strings"
	"testing"

	"ispilolite/internal/models"
)

func TestMaskContactPhoneNeverReturnsFullNumber(t *testing.T) {
	const phone = "+254712345678"
	masked := maskContactPhone(phone)
	if masked == phone {
		t.Fatalf("masked phone must not equal the full number")
	}
	if !strings.HasPrefix(masked, "+254") || !strings.HasSuffix(masked, "78") {
		t.Fatalf("unexpected masked format: %q", masked)
	}
	if got := maskContactPhone("123"); got != "••••" {
		t.Fatalf("short phone should be fully masked, got %q", got)
	}
}

func TestRequesterContactReleasedOnlyAfterAcceptance(t *testing.T) {
	cases := []struct {
		status            string
		viewerIsRequester bool
		viewerIsProvider  bool
		want              bool
	}{
		{status: "open", viewerIsProvider: true, want: false},
		{status: "quoted", viewerIsProvider: true, want: false},
		{status: "assigned", viewerIsProvider: true, want: false},
		{status: "accepted", viewerIsProvider: true, want: true},
		{status: "scheduled", viewerIsProvider: true, want: true},
		{status: "in_progress", viewerIsProvider: true, want: true},
		{status: "completed", viewerIsProvider: true, want: true},
		{status: "open", viewerIsRequester: true, want: true},
		{status: "open", want: false},
	}
	for _, tc := range cases {
		if got := requesterContactReleased(tc.status, tc.viewerIsRequester, tc.viewerIsProvider); got != tc.want {
			t.Errorf("requesterContactReleased(%q, requester=%v, provider=%v)=%v want %v", tc.status, tc.viewerIsRequester, tc.viewerIsProvider, got, tc.want)
		}
	}
}

func TestInstallerContactReleasedWhenWorkStarts(t *testing.T) {
	for _, status := range []string{"open", "assigned", "accepted", "scheduled", "cancelled"} {
		if installerContactReleased(status) {
			t.Errorf("installer contact must stay masked for %q", status)
		}
	}
	for _, status := range []string{"in_progress", "completed"} {
		if !installerContactReleased(status) {
			t.Errorf("installer contact must be released for %q", status)
		}
	}
}

func TestInstallerIdentityPrefersTechnician(t *testing.T) {
	job := &models.JobRequest{
		Mode:                 "direct",
		TechnicianID:         "tech-profile",
		AssignedISPID:        "isp-user",
		AssignedTechnicianID: "assigned-tech",
	}
	id, role := installerIdentity(job)
	if id != "assigned-tech" || role != "technician" {
		t.Fatalf("got %q/%q, want assigned-tech/technician", id, role)
	}
	job.AssignedTechnicianID = ""
	id, role = installerIdentity(job)
	if id != "tech-profile" || role != "technician" {
		t.Fatalf("got %q/%q, want tech-profile/technician", id, role)
	}
	job.TechnicianID = ""
	id, role = installerIdentity(job)
	if id != "isp-user" || role != "isp" {
		t.Fatalf("got %q/%q, want isp-user/isp", id, role)
	}
}
