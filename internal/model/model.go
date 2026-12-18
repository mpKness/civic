// Package model defines the jurisdiction-neutral data model for civic.
//
// Nothing in this package may know about a specific city or body. Source
// adapters translate their pages into these types; city-specific wording is
// kept in the *Raw fields so that nothing the source said is lost when it is
// normalized.
//
// Provenance rule: every fact that came from a fetched page carries the ID of
// the SourceRecord it was parsed from (SourceRecordID).
package model

import (
	"fmt"
	"time"
)

// ID is a database row identifier. Zero means "not stored yet".
type ID = int64

// Date is a calendar date without a time zone (meeting dates, effective
// dates). It is stored as YYYY-MM-DD.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// ParseDate parses YYYY-MM-DD.
func ParseDate(s string) (Date, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return Date{}, fmt.Errorf("parse date %q: %w", s, err)
	}
	return DateOf(t), nil
}

// DateOf returns the calendar date of t in t's location.
func DateOf(t time.Time) Date {
	y, m, d := t.Date()
	return Date{y, m, d}
}

// IsZero reports whether d is unset.
func (d Date) IsZero() bool { return d == Date{} }

func (d Date) String() string {
	if d.IsZero() {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day)
}

// Time returns midnight UTC on d.
func (d Date) Time() time.Time { return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC) }

// Before reports whether d is strictly before o.
func (d Date) Before(o Date) bool { return d.Time().Before(o.Time()) }

// Jurisdiction is a government: a city, county, regional government or state.
type Jurisdiction struct {
	ID   ID
	Slug string // stable key, e.g. "portland-or"
	Name string
	Kind string // city, county, regional, state
}

// Body is a decision-making body within a jurisdiction (a council, a
// committee, a legislative chamber, a board).
type Body struct {
	ID             ID
	JurisdictionID ID
	ParentID       ID // 0 if top level; committees point at their council
	Slug           string
	Name           string
	Kind           string // council, committee, chamber, board
}

// Person is someone who acts in the record: an elected official who moves,
// seconds or votes, or a staff member who introduces items.
type Person struct {
	ID          ID
	DisplayName string
	SortName    string
}

// PersonAlias maps a name as written by a source (often a surname only) to a
// person, scoped to a body and a period of time.
type PersonAlias struct {
	PersonID  ID
	BodyID    ID
	Alias     string
	ValidFrom Date // zero means open-ended
	ValidTo   Date // zero means open-ended
}

// Membership records who sat on a body, in what role, and when.
type Membership struct {
	PersonID ID
	BodyID   ID
	Role     string // e.g. councilor, mayor, chair
	District string
	Start    Date
	End      Date
}

// SourceRecord is one fetched resource. The body itself lives in the raw
// blob store under SHA256; this row is the provenance anchor for every fact
// parsed from it.
type SourceRecord struct {
	ID           ID
	URL          string // URL as requested
	FinalURL     string // URL after redirects
	FetchedAt    time.Time
	HTTPStatus   int
	ContentType  string
	SHA256       string // hex
	Size         int64
	ETag         string
	LastModified string
	AdapterID    string
	PageKind     string // adapter-defined classification
}

// ParseRun records one parse of one source record, so records parsed by an
// old parser version can be found and re-parsed.
type ParseRun struct {
	ID             ID
	SourceRecordID ID
	AdapterID      string
	ParserVersion  string
	RanAt          time.Time
	Error          string
}

// Meeting is one session of a body.
type Meeting struct {
	ID             ID
	BodyID         ID
	Date           Date
	StartsAt       time.Time // zero if only the date is known
	Kind           string    // regular, special, work_session, hearing; "" if unknown
	AgendaURL      string
	ExternalID     string
	SourceRecordID ID
}

// AgendaItem is one item on a meeting's agenda, in the order the agenda
// lists it. It names its document by URL and number rather than by ID, so
// items can be shown before the document's own page has been fetched.
type AgendaItem struct {
	ID             ID
	MeetingID      ID
	AgendaURL      string
	ExternalID     string // the source's ID for the item, e.g. "relation-26483"
	Seq            int    // position on the agenda, from 1
	Number         string // item number as printed; "" for unnumbered items
	Section        string // e.g. "Consent agenda"
	DocumentURL    string
	DocumentNumber string // e.g. "2026-413"
	Title          string // the document's title, or the item's note when it has no document
	DocType        string
	TimeRequested  string
	Note           string // e.g. "Second reading agenda item"
	Disposition    string // the body's action as the agenda records it; "" before the meeting
	SourceRecordID ID
}

// DocumentStatus is a small normalized status. The source's own wording is
// kept in Document.StatusRaw.
type DocumentStatus string

const (
	StatusUnknown    DocumentStatus = ""
	StatusPending    DocumentStatus = "pending" // introduced, not yet finally acted on
	StatusPassed     DocumentStatus = "passed"  // passed, adopted, accepted
	StatusFailed     DocumentStatus = "failed"  // failed, rejected
	StatusWithdrawn  DocumentStatus = "withdrawn"
	StatusPlacedFile DocumentStatus = "placed_on_file"
	StatusReferred   DocumentStatus = "referred"
)

// Document is an item of legislation or business: an ordinance, resolution,
// report, bill.
type Document struct {
	ID                   ID
	JurisdictionID       ID
	AdapterID            string
	ExternalID           string // the adapter's primary key for this document
	DocType              string // ordinance, resolution, report, ... (lowercase)
	Title                string
	ShortTitle           string
	Status               DocumentStatus
	StatusRaw            string
	AmendedByBody        bool
	IntroducedByText     string
	IntroducedByPersonID ID
	Department           string
	// Summary is a sentence or two on what the document does, from the
	// source's own purpose statement; "" when the source gives none.
	Summary         string
	FinalActionDate Date
	EffectiveDate   Date
	CanonicalURL    string
	SourceRecordID  ID
}

// DocumentIdentifier is one of possibly several numbers a document carries.
// Reference is a mention, in a document's text or links, of another record:
// an ordinance, resolution or document number, a code chapter, an archive
// link. Kinds and value formats are adapter-defined. Whether the value
// matches a stored or catalogued document is decided at query time, so a
// reference resolves as soon as its target is crawled.
type Reference struct {
	DocumentID     ID
	Kind           string // e.g. ordinance, resolution, document, code, archive
	Value          string // e.g. "192171", "2026-311", "chapter 17.112", a URL
	Context        string // the sentence it appears in
	SourceRecordID ID
}

// Place kinds. A place is a location a document's text names: where it
// applies, not who was involved.
const (
	PlaceAddress      = "address"      // a street address, e.g. "7250 NE Lombard St"
	PlaceTaxLot       = "taxlot"       // a county property ID, e.g. "R216764"
	PlaceStreet       = "street"       // a street with no house number, e.g. "SE Stark St"
	PlaceNeighborhood = "neighborhood" // one of the city's official neighborhoods
	PlaceArea         = "area"         // a named part of the city, e.g. "Central Eastside"
	PlaceDistrict     = "district"     // a council district, value "1" to "4"
	PlaceCitywide     = "citywide"     // the text says it applies citywide
)

// Place is a location named in a document's page text. Adapters find them;
// whether a document is linked to an area of the city is decided later, by
// a person, from suggestions built on these.
type Place struct {
	DocumentID     ID
	Kind           string // see Place* constants
	Value          string // normalized, e.g. "7250 NE Lombard St", "Cully", "3"
	Text           string // as written on the page
	Context        string // the sentence it appears in
	InTitle        bool   // named in the document's title: what it is about
	SourceRecordID ID
}

// CatalogEntry is a document as a source's listing shows it, whether or not
// its own page has been fetched. The catalog lets references to documents we
// haven't crawled resolve to "known, not yet fetched" instead of "unknown".
type CatalogEntry struct {
	AdapterID      string
	URL            string
	ExternalID     string // the source's document number, e.g. "2026-311"
	Number         string // number given on final action, e.g. ordinance "192250"; "" if none
	DocType        string
	Title          string
	Disposition    string
	ListedDate     Date // the date the listing shows (meeting, final disposition or last action)
	SourceRecordID ID
	SeenAt         time.Time
}

type DocumentIdentifier struct {
	DocumentID ID
	Scheme     string // document_number, ordinance_number, resolution_number, bill, ...
	Value      string
}

// EventAction is the normalized action taken at one appearance of a document.
type EventAction string

const (
	ActionOther                 EventAction = "other"
	ActionIntroduced            EventAction = "introduced"
	ActionContinued             EventAction = "continued"
	ActionAmended               EventAction = "amended"
	ActionPassedToSecondReading EventAction = "passed_to_second_reading"
	ActionPassed                EventAction = "passed"
	ActionFailed                EventAction = "failed"
	ActionReferred              EventAction = "referred"
	ActionWithdrawn             EventAction = "withdrawn"
	ActionPlacedOnFile          EventAction = "placed_on_file"
	ActionAccepted              EventAction = "accepted"
	ActionAdopted               EventAction = "adopted"
)

// DocumentEvent is one appearance of a document in its history: a date, a
// body, and what happened.
type DocumentEvent struct {
	ID             ID
	DocumentID     ID
	MeetingID      ID
	BodyID         ID
	OccurredOn     Date
	Seq            int // order within the document's history
	AgendaItemRef  string
	AgendaKind     string // e.g. "Time certain", "Consent"; as given
	Action         EventAction
	AmendedAction  bool // action was taken "as amended"
	ActionRaw      string
	NotesRaw       string // remaining text, verbatim
	SourceRecordID ID
}

// MotionResult is the outcome of a motion as stated by the source. It is left
// empty when the source states none; civic never infers outcomes from tallies.
type MotionResult string

const (
	ResultUnstated  MotionResult = ""
	ResultPassed    MotionResult = "passed"
	ResultFailed    MotionResult = "failed"
	ResultWithdrawn MotionResult = "withdrawn"
	ResultNotCalled MotionResult = "not_called"
)

// Motion is a motion made during an event.
type Motion struct {
	ID               ID
	EventID          ID
	Seq              int
	Kind             string // amend, substitute, refer, adopt, other
	TextRaw          string
	AmendmentLabel   string // e.g. "Novick 4", when the motion names an amendment
	AmendmentID      ID
	MoverNameRaw     string
	MoverPersonID    ID
	SeconderNameRaw  string
	SeconderPersonID ID
	Result           MotionResult
	SourceRecordID   ID
}

// RollCall is one recorded vote. A motion can have several (a divided
// question), and a final-passage vote may have no explicit motion.
type RollCall struct {
	ID             ID
	EventID        ID
	MotionID       ID // 0 if not tied to a motion (e.g. final passage)
	Seq            int
	QuestionRaw    string // what was voted on, as written
	Result         MotionResult
	SourceRecordID ID
}

// VoteValue is how one person voted.
type VoteValue string

const (
	VoteYes     VoteValue = "yes"
	VoteNo      VoteValue = "no"
	VoteAbstain VoteValue = "abstain"
	VoteAbsent  VoteValue = "absent"
	VoteRecused VoteValue = "recused"
	VoteExcused VoteValue = "excused"
)

// Vote is one person's vote in a roll call.
type Vote struct {
	RollCallID     ID
	PersonID       ID // 0 if the name could not be resolved
	NameRaw        string
	Value          VoteValue
	ValueRaw       string // e.g. "Aye", "Nay"
	SourceRecordID ID
}

// Amendment is a proposed amendment to a document, identified by label.
type Amendment struct {
	ID             ID
	DocumentID     ID
	Label          string // e.g. "Novick 4"
	Status         string // approved, failed, withdrawn, approved_and_failed, other
	StatusRaw      string
	OfferedOn      Date
	FileURL        string
	TitleRaw       string // full link text
	SourceRecordID ID
}

// FileKind classifies a file attached to a document.
type FileKind string

const (
	FileText             FileKind = "text"
	FileExhibit          FileKind = "exhibit"
	FileAmendment        FileKind = "amendment"
	FilePresentation     FileKind = "presentation"
	FileTestimonyList    FileKind = "testimony_list"
	FileWrittenTestimony FileKind = "written_testimony"
	FileSupplemental     FileKind = "supplemental"
	FileImpactStatement  FileKind = "impact_statement"
	FileOther            FileKind = "other"
)

// DocumentFile is a file linked from a document page. FetchedRecordID is set
// once the file itself has been downloaded and stored.
type DocumentFile struct {
	ID              ID
	DocumentID      ID
	Kind            FileKind
	Label           string
	URL             string
	SizeText        string
	FetchedRecordID ID
	SourceRecordID  ID
}

// SubmitterKind says what kind of party gave testimony. It drives the
// privacy policy: individuals are not shown publicly by default.
type SubmitterKind string

const (
	SubmitterUnknown      SubmitterKind = "" // treated as an individual
	SubmitterIndividual   SubmitterKind = "individual"
	SubmitterOrganization SubmitterKind = "organization"
	SubmitterOfficial     SubmitterKind = "official"
)

// Position is the position a testifier stated for themselves.
type Position string

const (
	PositionUnstated           Position = ""
	PositionSupport            Position = "support"
	PositionOppose             Position = "oppose"
	PositionSupportWithChanges Position = "support_with_changes"
	PositionNeutral            Position = "neutral"
	PositionOther              Position = "other"
)

// Testimony is one piece of public testimony, stored exactly as given.
// Displaying the submitter's name goes through package privacy.
type Testimony struct {
	ID             ID
	DocumentID     ID
	EventID        ID
	SubmitterName  string
	Organization   string
	SubmitterKind  SubmitterKind
	Position       Position
	PositionRaw    string
	Comment        string
	SubmittedAt    time.Time
	Channel        string // written, oral, list
	ExternalID     string
	ClassifiedBy   string // how SubmitterKind was decided: source, rule or override
	SourceRecordID ID
}

// Issue is a curated group of documents about one matter. Its summary is
// written by a person and must describe, not characterize.
type Issue struct {
	ID      ID
	Slug    string
	Title   string
	Summary string
}

// IssueDocument links a document into an issue.
type IssueDocument struct {
	IssueID      ID
	DocumentID   ID
	RelationNote string
}
