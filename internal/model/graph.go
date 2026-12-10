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
