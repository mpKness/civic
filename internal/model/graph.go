package model

// DocumentGraph is a document with everything parsed from its page. Adapters
// return it with IDs unset and names raw; the ingester resolves bodies and
// people and the store saves it in one transaction.
type DocumentGraph struct {
	Document    Document
	Identifiers []DocumentIdentifier
	Events      []EventGraph
	Amendments  []Amendment
	Files       []DocumentFile
	References  []Reference
	Places      []Place
	// Text is the page's readable text (no history table), kept only in
	// the search index.
	Text string
}

// EventGraph is one history entry with its motions and roll calls.
type EventGraph struct {
	Event     DocumentEvent
	BodyName  string   // body as named by the source, e.g. "City Council"
	Meeting   *Meeting // meeting to link or create; BodyID is filled by the ingester
	Motions   []Motion
	RollCalls []RollCallGraph
}

// RollCallGraph is a roll call with its votes.
type RollCallGraph struct {
	RollCall    RollCall
	MotionIndex int // index into EventGraph.Motions, or -1
	Votes       []Vote
}

// Identifier returns the value of the first identifier with the given scheme.
func (g *DocumentGraph) Identifier(scheme string) string {
	for _, id := range g.Identifiers {
		if id.Scheme == scheme {
			return id.Value
		}
	}
	return ""
}

// AgendaGraph is one published agenda page: the sessions it schedules and
// their items in agenda order. It is saved whole, replacing any earlier
// parse of the same page, since agendas are edited until the meeting.
type AgendaGraph struct {
	URL      string
	BodyName string // body as named by the source, e.g. "City Council"
	Sessions []AgendaSession
}

// AgendaSession is one meeting on an agenda.
type AgendaSession struct {
	Meeting Meeting // BodyID is filled by the ingester
	Status  string  // the source's session status, e.g. "Adjourned"; "" before the meeting
	Items   []AgendaItem
}
