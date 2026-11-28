package githubclient

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/hellej/pr-slack-reminder-action/internal/models"
	"github.com/hellej/pr-slack-reminder-action/internal/utilities"
)

const rateLimitField = "rateLimit"

const enrichBatchSize = 25

type graphqlQuery struct {
	text              string
	variables         map[string]any
	aliases           []string
	repositoryByAlias map[string]models.Repository
	referenceByAlias  map[string]models.PullRequestRef // PR queries only
}

func assembleQuery(variableDeclarations, aliasSelections []string, fragment string) string {
	return fmt.Sprintf(
		"query(%s){\n  %s { cost remaining limit }\n%s\n}\n%s",
		strings.Join(variableDeclarations, ","),
		rateLimitField,
		strings.Join(aliasSelections, "\n"),
		fragment,
	)
}

type rateLimitNode struct {
	Cost      int `json:"cost"`
	Remaining int `json:"remaining"`
	Limit     int `json:"limit"`
}

// The aliases are generated, so they are decoded by name rather than by struct field.
type aliasedData[T any] struct {
	RateLimit rateLimitNode
	ByAlias   map[string]*T
}

func (d *aliasedData[T]) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}

	d.ByAlias = map[string]*T{}
	for field, value := range fields {
		if field == rateLimitField {
			if err := json.Unmarshal(value, &d.RateLimit); err != nil {
				return err
			}
			continue
		}
		var node *T
		if err := json.Unmarshal(value, &node); err != nil {
			return err
		}
		d.ByAlias[field] = node
	}
	return nil
}

func logRateLimit(rateLimit rateLimitNode) {
	log.Printf(
		"GraphQL rate limit: cost %d, remaining %d of %d",
		rateLimit.Cost, rateLimit.Remaining, rateLimit.Limit,
	)
}

// The spread name and the definition are built together so that they cannot drift apart.
type pullRequestFragment struct {
	name string
	text string
}

func newPullRequestFragment(name, selection string) pullRequestFragment {
	return pullRequestFragment{
		name: name,
		text: fmt.Sprintf("fragment %s on PullRequest {\n%s\n}", name, selection),
	}
}

func (f pullRequestFragment) selection() pullRequestSelection {
	return pullRequestSelection{
		definitions: f.text,
		body:        func(string) string { return "..." + f.name },
	}
}

// Selected only when the client reads assignees, by the enrichment and GetPRs queries alone. See
// [githubclient.spec.md § Behaviour](githubclient.spec.md#behaviour)
const assignedActorsSelection = `
  assignedActors(first: 10) { nodes { __typename ... on User { login name } } }`

func withAssignedActorsIf(isReadingAssignees bool, selection string) string {
	if !isReadingAssignees {
		return selection
	}
	return selection + assignedActorsSelection
}

// What each aliased pullRequest selects. The body gets the alias's own number variable, such as
// "$num0", for a field taking the PR number as an argument. A fragment cannot carry it.
type pullRequestSelection struct {
	definitions string // fragment definitions appended after the operation, empty when none
	body        func(numberVariable string) string
}

func buildPullRequestsQuery(
	references []models.PullRequestRef, selection pullRequestSelection,
) graphqlQuery {
	query := graphqlQuery{
		variables:         map[string]any{},
		aliases:           make([]string, len(references)),
		repositoryByAlias: map[string]models.Repository{},
		referenceByAlias:  map[string]models.PullRequestRef{},
	}
	variableDeclarations := make([]string, 0, 3*len(references))
	pullRequestSelections := make([]string, len(references))

	for index, reference := range references {
		alias := fmt.Sprintf("p%d", index)
		ownerVariable := fmt.Sprintf("owner%d", index)
		nameVariable := fmt.Sprintf("name%d", index)
		numberVariable := fmt.Sprintf("num%d", index)

		query.aliases[index] = alias
		query.repositoryByAlias[alias] = reference.Repository
		query.referenceByAlias[alias] = reference
		query.variables[ownerVariable] = reference.Repository.Owner
		query.variables[nameVariable] = reference.Repository.Name
		query.variables[numberVariable] = reference.Number
		variableDeclarations = append(
			variableDeclarations,
			"$"+ownerVariable+":String!", "$"+nameVariable+":String!", "$"+numberVariable+":Int!",
		)
		pullRequestSelections[index] = fmt.Sprintf(
			"  %s: repository(owner:$%s,name:$%s){ pullRequest(number:$%s){ %s } }",
			alias, ownerVariable, nameVariable, numberVariable, selection.body("$"+numberVariable),
		)
	}

	query.text = assembleQuery(variableDeclarations, pullRequestSelections, selection.definitions)
	return query
}

type pullRequestWrapperNode struct {
	PullRequest *pullRequestNode `json:"pullRequest"`
}

func errorsForAlias(alias string, hardError error, fieldErrors []fieldError) error {
	aliasErrors := []error{}

	var prError pullRequestError
	if errors.As(hardError, &prError) && prError.alias == alias {
		aliasErrors = append(aliasErrors, prError)
	}
	for _, err := range fieldErrors {
		if err.alias == alias {
			aliasErrors = append(aliasErrors, err)
		}
	}
	return errors.Join(aliasErrors...)
}

var errNoPullRequestReturned = errors.New("no pull request returned")

func logEnrichment(repository models.Repository, number int, node pullRequestNode, err error) {
	if err != nil {
		log.Printf("Unable to fetch reviews/comments for PR #%d: %v", number, err)
		return
	}
	log.Printf(
		"Found %d reviews, %d timeline comments and %d review threads for PR %v/%d, mergeable: %q, "+
			"first ready for review: %s",
		len(node.Reviews.Nodes), len(node.Comments.Nodes), len(node.ReviewThreads.Nodes),
		repository, number, node.Mergeable, firstReadyForReviewLogText(node),
	)
}

// A PR with a fetch error has its own error line, and its assignees may be unread.
func (c *client) logAssignees(pr PR) {
	if !c.isReadingAssignees || !pr.HasCompleteReviewerInfo {
		return
	}
	assigneeLogins := utilities.Map(pr.Assignees, func(assignee Collaborator) string { return assignee.Login })
	log.Printf(
		"Assignees of PR %v/%d: %s",
		pr.Repository, pr.GetNumber(), cmp.Or(strings.Join(assigneeLogins, ", "), "none"),
	)
}

func firstReadyForReviewLogText(node pullRequestNode) string {
	readyAt := firstReadyForReviewEventAt(node)
	if readyAt == nil {
		return "never"
	}
	return readyAt.Format(time.RFC3339)
}
