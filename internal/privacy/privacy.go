// Package privacy decides what parts of the record may be shown publicly.
//
// civic stores testimony exactly as given. Presentation goes through a
// Policy so that private individuals' names are not shown by default while
// organizations and public officials are. Every place that displays a
// testimony submitter must call Policy.DisplayName.
package privacy

import "github.com/mpKness/civic/internal/model"

// Policy decides how a testimony submitter is displayed.
type Policy interface {
	// DisplayName returns the name to show and whether it is the real name.
	DisplayName(t model.Testimony) (name string, shown bool)
}

// Default shows organizations and officials and withholds individuals.
// Submitters of unknown kind are treated as individuals.
type Default struct{}

// Placeholder is shown in place of a withheld name.
const Placeholder = "Individual"

// DisplayName implements Policy.
func (Default) DisplayName(t model.Testimony) (string, bool) {
	switch t.SubmitterKind {
	case model.SubmitterOrganization:
		if t.Organization != "" {
			return t.Organization, true
		}
		return t.SubmitterName, true
	case model.SubmitterOfficial:
		return t.SubmitterName, true
	}
	if t.Organization != "" {
		// An individual testifying for an organization: show the organization only.
		return Placeholder + " (" + t.Organization + ")", false
	}
	return Placeholder, false
}

// ShowAll displays every name as given. For local administrative use only.
type ShowAll struct{}

// DisplayName implements Policy.
func (ShowAll) DisplayName(t model.Testimony) (string, bool) {
	if t.SubmitterName == "" {
		return t.Organization, true
	}
	if t.Organization != "" && t.Organization != t.SubmitterName {
		return t.SubmitterName + " (" + t.Organization + ")", true
	}
	return t.SubmitterName, true
}
