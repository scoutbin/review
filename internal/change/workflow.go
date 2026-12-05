package change

// MaxWorkflows bounds the workflows and action files of a change that are
// read. Those after the first MaxWorkflows are not parsed.
const MaxWorkflows = 50

// WorkflowFinding is one thing a workflow or action file introduced or
// altered. Rule says which check found it, Job names the job (empty for the
// workflow itself and for the steps of an action file), Step labels the step
// and Line stands in the head. Detail is the text of the finding, and Parts
// the same text in pieces, with the values of the change set apart. A finding
// that is not Notable is listed with --all and in JSON only.
type WorkflowFinding struct {
	Rule    string
	Job     string
	Step    string
	Detail  string
	Parts   Parts
	Line    int
	Notable bool
}
