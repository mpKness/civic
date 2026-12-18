package web

import "testing"

func TestTopicFor(t *testing.T) {
	cases := []struct{ dept, title, want string }{
		{"Planning and Sustainability (BPS)", "Adopt the Critical Energy Infrastructure Hub Policy Project", "environment"},
		{"Portland's Homeless Response", "Presentation of the Ombudsman's report", "homelessness"},
		{"Housing Bureau", "Adopt the Unified Housing Strategy", "housing"},
		{"Transportation", "Amend Transportation Utility Fee Code", "transportation"},
		{"Grants Management", "Appropriate grant award for English as a second language driver education", "budget"},
		{"", "Oversight hearing on Urban Alchemy", "homelessness"},
		{"", "Ratify a collective bargaining agreement with the Portland Fire Fighters' Association", "safety"},
		{"", "Committee Chair updates", "governance"},
		{"Community Health", "Create Medicare for all", "health"},
		{"", "Appropriate funds for the driver education program", "budget"},
		{"", "Something unrelated", ""},
	}
	for _, c := range cases {
		if got, _ := topicFor(c.dept, c.title); got != c.want {
			t.Errorf("topicFor(%q, %q) = %q, want %q", c.dept, c.title, got, c.want)
		}
	}
}

func TestEmergencyTitle(t *testing.T) {
	if e, title := emergencyTitle("ordinance", "*Declare a 120-day moratorium"); !e || title != "Declare a 120-day moratorium" {
		t.Errorf("got %v %q", e, title)
	}
	if e, _ := emergencyTitle("emergency ordinance", "Pay settlement"); !e {
		t.Error("emergency doc type not flagged")
	}
	if e, _ := emergencyTitle("ordinance", "Amend code"); e {
		t.Error("plain ordinance flagged")
	}
}
