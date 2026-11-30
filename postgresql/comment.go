package postgresql

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/lib/pq"
)

// commentAttr is the COMMENT ON of the objects that have one: databases,
// roles, schemas, extensions, functions, foreign servers, publications and
// subscriptions.
const commentAttr = "comment"

// commentSchema is the "comment" attribute of a resource.
//
// It is managed only once it is set in the configuration: an object whose
// comment was set outside of Terraform keeps it as long as the attribute is
// absent, so adding the attribute to the provider changes nothing for existing
// configurations. An empty string removes the comment.
func commentSchema(object string) *schema.Schema {
	return &schema.Schema{
		Type:     schema.TypeString,
		Optional: true,
		Description: fmt.Sprintf(
			"The comment of the %s. Left as it is when not set; an empty string removes it.",
			object,
		),
		DiffSuppressFunc: suppressUnmanagedComment,
	}
}

// suppressUnmanagedComment hides the difference between the comment in the
// database and the state when the configuration does not set the attribute.
func suppressUnmanagedComment(_, _, _ string, d *schema.ResourceData) bool {
	config := d.GetRawConfig()
	if config.IsNull() || !config.IsKnown() || !config.Type().IsObjectType() ||
		!config.Type().HasAttribute(commentAttr) {
		return false
	}
	return config.GetAttr(commentAttr).IsNull()
}

// setComment runs COMMENT ON <object> when the comment changed (or is set on
// creation). object is the SQL target, already quoted, e.g. `ROLE "app"`.
// For objects inside a database (schemas, functions...), db must be connected
// to that database.
func setComment(db QueryAble, d *schema.ResourceData, object string) error {
	if !d.HasChange(commentAttr) {
		return nil
	}

	comment := d.Get(commentAttr).(string)
	value := "NULL"
	if comment != "" {
		value = pq.QuoteLiteral(comment)
	}

	if _, err := db.Exec(fmt.Sprintf("COMMENT ON %s IS %s", object, value)); err != nil {
		return fmt.Errorf("could not set comment on %s: %w", object, err)
	}
	return nil
}

// setCommentAsOwner runs setComment as a member of owner when the current user
// is not a superuser (e.g. on AWS RDS): only the owner of an object may comment
// on it. An empty owner means the current user.
func setCommentAsOwner(txn *sql.Tx, d *schema.ResourceData, object, owner string) error {
	if !d.HasChange(commentAttr) {
		return nil
	}
	var roles []string
	if owner != "" {
		roles = []string{owner}
	}
	return withRolesGranted(txn, roles, func() error {
		return setComment(txn, d, object)
	})
}

// readComment reads a comment with query, which returns one nullable text
// column (obj_description or shobj_description), and stores it in the state.
// A missing row leaves the state as it is: the caller reports missing objects.
func readComment(db QueryAble, d *schema.ResourceData, query string, args ...any) error {
	var comment sql.NullString
	err := db.QueryRow(query, args...).Scan(&comment)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return fmt.Errorf("could not read comment: %w", err)
	}
	d.Set(commentAttr, comment.String)
	return nil
}
