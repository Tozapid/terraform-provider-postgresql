package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/lib/pq"
)

const (
	eventTriggerNameAttr           = "name"
	eventTriggerDatabaseAttr       = "database"
	eventTriggerOnAttr             = "on"
	eventTriggerFunctionAttr       = "function"
	eventTriggerFunctionSchemaAttr = "function_schema"
	eventTriggerFilterAttr         = "filter"
	eventTriggerStatusAttr         = "status"
	eventTriggerOwnerAttr          = "owner"
)

// eventTriggerStatuses maps the status to pg_event_trigger.evtenabled and the
// ALTER EVENT TRIGGER clause.
var eventTriggerStatuses = map[string]struct{ enabled, clause string }{
	"enable":         {"O", "ENABLE"},
	"disable":        {"D", "DISABLE"},
	"enable_replica": {"R", "ENABLE REPLICA"},
	"enable_always":  {"A", "ENABLE ALWAYS"},
}

func resourcePostgreSQLEventTrigger() *schema.Resource {
	return &schema.Resource{
		Create: PGResourceFunc(resourcePostgreSQLEventTriggerCreate),
		Read:   PGResourceFunc(resourcePostgreSQLEventTriggerRead),
		Update: PGResourceFunc(resourcePostgreSQLEventTriggerUpdate),
		Delete: PGResourceFunc(resourcePostgreSQLEventTriggerDelete),
		Importer: &schema.ResourceImporter{
			StateContext: importEventTrigger,
		},

		Schema: map[string]*schema.Schema{
			commentAttr: commentSchema("event trigger"),
			eventTriggerNameAttr: {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "The name of the event trigger.",
			},
			eventTriggerDatabaseAttr: {
				Type:        schema.TypeString,
				Optional:    true,
				Computed:    true,
				ForceNew:    true,
				Description: "The database of the event trigger. The database of the provider when not set.",
			},
			eventTriggerOnAttr: {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
				ValidateFunc: validation.StringInSlice(
					[]string{"ddl_command_start", "ddl_command_end", "sql_drop", "table_rewrite", "login"}, false,
				),
				Description: "The event: ddl_command_start, ddl_command_end, sql_drop, table_rewrite or login (PostgreSQL 17+).",
			},
			eventTriggerFunctionAttr: {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "The function called, which takes no argument and returns event_trigger.",
			},
			eventTriggerFunctionSchemaAttr: {
				Type:        schema.TypeString,
				Optional:    true,
				Default:     "public",
				ForceNew:    true,
				Description: "The schema of the function. Default public.",
			},
			eventTriggerFilterAttr: {
				Type:     schema.TypeList,
				Optional: true,
				ForceNew: true,
				MaxItems: 1,
				Elem: &schema.Resource{Schema: map[string]*schema.Schema{
					"variable": {
						Type:         schema.TypeString,
						Required:     true,
						ForceNew:     true,
						ValidateFunc: validation.StringInSlice([]string{"TAG"}, false),
						Description:  "The filter variable. Only TAG is supported by PostgreSQL.",
					},
					"values": {
						Type:     schema.TypeList,
						Required: true,
						ForceNew: true,
						MinItems: 1,
						Elem:     &schema.Schema{Type: schema.TypeString},
						// PostgreSQL keeps tags in upper case (imported ones too).
						DiffSuppressFunc: func(k, old, new string, _ *schema.ResourceData) bool {
							return !strings.HasSuffix(k, ".#") && sameTags([]string{old}, []string{new})
						},
						Description: "The command tags that fire the trigger, e.g. \"DROP TABLE\".",
					},
				}},
				Description: "Fires the trigger only for these command tags (WHEN TAG IN (...)).",
			},
			eventTriggerStatusAttr: {
				Type:         schema.TypeString,
				Optional:     true,
				Default:      "enable",
				ValidateFunc: validation.StringInSlice([]string{"enable", "disable", "enable_replica", "enable_always"}, false),
				Description:  "When the trigger fires: enable, disable, enable_replica or enable_always. Default enable.",
			},
			eventTriggerOwnerAttr: {
				Type:        schema.TypeString,
				Optional:    true,
				Computed:    true,
				Description: "The owner of the event trigger. The current user when not set.",
			},
		},
	}
}

func eventTriggerObject(d *schema.ResourceData) string {
	return "EVENT TRIGGER " + pq.QuoteIdentifier(d.Get(eventTriggerNameAttr).(string))
}

func resourcePostgreSQLEventTriggerCreate(db *DBConnection, d *schema.ResourceData) error {
	if !db.featureSupported(featureEventTrigger) {
		return fmt.Errorf("postgresql_event_trigger is not supported by PostgreSQL %s", db.version)
	}
	if d.Get(eventTriggerOnAttr).(string) == "login" && !db.featureSupported(featureEventTriggerLogin) {
		return fmt.Errorf("event triggers on login need PostgreSQL 17 or above (server is %s)", db.version)
	}

	database := getDatabase(d, db.client.databaseName)
	txn, err := startTransaction(db.client, database)
	if err != nil {
		return err
	}
	defer deferredRollback(txn)

	query := fmt.Sprintf("CREATE EVENT TRIGGER %s ON %s",
		pq.QuoteIdentifier(d.Get(eventTriggerNameAttr).(string)), d.Get(eventTriggerOnAttr).(string))
	if filters := d.Get(eventTriggerFilterAttr).([]any); len(filters) > 0 && filters[0] != nil {
		filter := filters[0].(map[string]any)
		var values []string
		for _, v := range filter["values"].([]any) {
			values = append(values, pq.QuoteLiteral(v.(string)))
		}
		query += fmt.Sprintf(" WHEN %s IN (%s)", filter["variable"].(string), strings.Join(values, ", "))
	}
	query += fmt.Sprintf(" EXECUTE FUNCTION %s.%s()",
		pq.QuoteIdentifier(d.Get(eventTriggerFunctionSchemaAttr).(string)),
		pq.QuoteIdentifier(d.Get(eventTriggerFunctionAttr).(string)))
	if !db.featureSupported(featureExecuteFunction) {
		query = strings.Replace(query, " EXECUTE FUNCTION ", " EXECUTE PROCEDURE ", 1)
	}

	if _, err := txn.Exec(query); err != nil {
		return fmt.Errorf("could not create event trigger: %w", err)
	}
	if err := setEventTriggerProperties(txn, d, true); err != nil {
		return err
	}
	if err := txn.Commit(); err != nil {
		return fmt.Errorf("could not commit event trigger: %w", err)
	}

	d.SetId(database + "." + d.Get(eventTriggerNameAttr).(string))
	return resourcePostgreSQLEventTriggerRead(db, d)
}

// setEventTriggerProperties applies status, owner and comment, those that can
// change without making the trigger again.
func setEventTriggerProperties(txn *sql.Tx, d *schema.ResourceData, creating bool) error {
	object := eventTriggerObject(d)

	if status := d.Get(eventTriggerStatusAttr).(string); d.HasChange(eventTriggerStatusAttr) && (!creating || status != "enable") {
		if _, err := txn.Exec(fmt.Sprintf("ALTER %s %s", object, eventTriggerStatuses[status].clause)); err != nil {
			return fmt.Errorf("could not set the status of the event trigger: %w", err)
		}
	}
	if owner := d.Get(eventTriggerOwnerAttr).(string); owner != "" && d.HasChange(eventTriggerOwnerAttr) {
		if _, err := txn.Exec(fmt.Sprintf("ALTER %s OWNER TO %s", object, pq.QuoteIdentifier(owner))); err != nil {
			return fmt.Errorf("could not set the owner of the event trigger: %w", err)
		}
	}
	return setComment(txn, d, object)
}

func resourcePostgreSQLEventTriggerUpdate(db *DBConnection, d *schema.ResourceData) error {
	txn, err := startTransaction(db.client, d.Get(eventTriggerDatabaseAttr).(string))
	if err != nil {
		return err
	}
	defer deferredRollback(txn)

	if err := setEventTriggerProperties(txn, d, false); err != nil {
		return err
	}
	if err := txn.Commit(); err != nil {
		return fmt.Errorf("could not commit event trigger: %w", err)
	}
	return resourcePostgreSQLEventTriggerRead(db, d)
}

func resourcePostgreSQLEventTriggerDelete(db *DBConnection, d *schema.ResourceData) error {
	txn, err := startTransaction(db.client, d.Get(eventTriggerDatabaseAttr).(string))
	if err != nil {
		return err
	}
	defer deferredRollback(txn)

	query := "DROP EVENT TRIGGER IF EXISTS " + pq.QuoteIdentifier(d.Get(eventTriggerNameAttr).(string))
	if _, err := txn.Exec(query); err != nil {
		return fmt.Errorf("could not drop event trigger: %w", err)
	}
	return txn.Commit()
}

func resourcePostgreSQLEventTriggerRead(db *DBConnection, d *schema.ResourceData) error {
	database, name, err := splitEventTriggerID(d.Id())
	if err != nil {
		return err
	}

	txn, err := startTransaction(db.client, database)
	if err != nil {
		return err
	}
	defer deferredRollback(txn)

	var event, functionSchema, function, enabled, owner, comment string
	var tags []string
	err = txn.QueryRow(
		`SELECT e.evtevent, n.nspname, p.proname, e.evtenabled, pg_catalog.pg_get_userbyid(e.evtowner),
		        COALESCE(e.evttags, '{}'), COALESCE(obj_description(e.oid, 'pg_event_trigger'), '')
		 FROM pg_catalog.pg_event_trigger e
		 JOIN pg_catalog.pg_proc p ON p.oid = e.evtfoid
		 JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
		 WHERE e.evtname = $1`,
		name,
	).Scan(&event, &functionSchema, &function, &enabled, &owner, pq.Array(&tags), &comment)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		log.Printf("[WARN] PostgreSQL event trigger %s not found in database %s", name, database)
		d.SetId("")
		return nil
	case err != nil:
		return fmt.Errorf("could not read event trigger %s: %w", name, err)
	}

	d.Set(eventTriggerNameAttr, name)
	d.Set(eventTriggerDatabaseAttr, database)
	d.Set(eventTriggerOnAttr, event)
	d.Set(eventTriggerFunctionAttr, function)
	d.Set(eventTriggerFunctionSchemaAttr, functionSchema)
	d.Set(eventTriggerOwnerAttr, owner)
	d.Set(commentAttr, comment)
	for status, s := range eventTriggerStatuses {
		if s.enabled == enabled {
			d.Set(eventTriggerStatusAttr, status)
		}
	}

	if len(tags) == 0 {
		d.Set(eventTriggerFilterAttr, nil)
	} else {
		// PostgreSQL keeps the tags in upper case; keep the order of the
		// configuration when it is the same set.
		values := tags
		if current := d.Get(eventTriggerFilterAttr).([]any); len(current) > 0 && current[0] != nil {
			var configured []string
			for _, v := range current[0].(map[string]any)["values"].([]any) {
				configured = append(configured, v.(string))
			}
			if sameTags(configured, tags) {
				values = configured
			}
		}
		d.Set(eventTriggerFilterAttr, []any{map[string]any{"variable": "TAG", "values": values}})
	}
	return nil
}

// sameTags compares command tags as PostgreSQL does: case-insensitively, in
// any order.
func sameTags(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	norm := func(s []string) []string {
		out := make([]string, len(s))
		for i, v := range s {
			out[i] = strings.ToUpper(strings.Join(strings.Fields(v), " "))
		}
		sort.Strings(out)
		return out
	}
	na, nb := norm(a), norm(b)
	for i := range na {
		if na[i] != nb[i] {
			return false
		}
	}
	return true
}

// splitEventTriggerID reads "<database>.<name>": database names may not
// contain dots here, trigger names may.
func splitEventTriggerID(id string) (string, string, error) {
	database, name, ok := strings.Cut(id, ".")
	if !ok || database == "" || name == "" {
		return "", "", fmt.Errorf("event trigger ID %q has not the expected format '<database>.<name>'", id)
	}
	return database, name, nil
}

func importEventTrigger(_ context.Context, d *schema.ResourceData, _ any) ([]*schema.ResourceData, error) {
	database, name, err := splitEventTriggerID(d.Id())
	if err != nil {
		return nil, err
	}
	d.Set(eventTriggerDatabaseAttr, database)
	d.Set(eventTriggerNameAttr, name)
	return []*schema.ResourceData{d}, nil
}
