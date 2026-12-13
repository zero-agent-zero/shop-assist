package postgres

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"shop-assist/internal/builder"
	"shop-assist/internal/partkey"
)

// matchPart gives a part that has no model key its key and joins it to the
// part that already holds that key, unless their specs conflict. A wrong
// merge is worse than a missed one, so any doubt leaves the parts apart.
// makerModel is the model name an AI read returned, used only when the
// titles give no key.
func matchPart(ctx context.Context, tx pgx.Tx, id int64, makerModel string) error {
	var category builder.Category
	var brand, title, titleEn string
	var key *string
	var specs builder.Specs
	var parser int
	err := tx.QueryRow(ctx, `SELECT category,brand,title,title_en,model_key,specs,parser_version
		FROM parts WHERE id=$1 FOR UPDATE`, id).Scan(&category, &brand, &title, &titleEn, &key, &specs, &parser)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil || key != nil {
		return err
	}
	k := partkey.Key(string(category), brand, titleEn, title)
	if k == "" && makerModel != "" {
		k = partkey.Key(string(category), brand, makerModel, "")
	}
	if k == "" {
		return nil
	}
	var otherID int64
	var otherSpecs builder.Specs
	var otherParser int
	err = tx.QueryRow(ctx, `SELECT id,specs,parser_version FROM parts WHERE category=$1 AND model_key=$2 AND id<>$3 FOR UPDATE`,
		category, k, id).Scan(&otherID, &otherSpecs, &otherParser)
	if errors.Is(err, pgx.ErrNoRows) {
		_, err = tx.Exec(ctx, `UPDATE parts SET model_key=$2 WHERE id=$1`, id, k)
		return err
	}
	if err != nil {
		return err
	}
	if diffs := partkey.Differences(otherSpecs, specs); len(diffs) > 0 {
		// Same name, different product: keep apart under a key that says how.
		_, err = tx.Exec(ctx, `UPDATE parts SET model_key=$2 WHERE id=$1
			AND NOT EXISTS (SELECT 1 FROM parts WHERE category=$3 AND model_key=$2)`,
			id, k+"|"+strings.Join(diffs, ","), category)
		return err
	}
	if differ, err := partsDifferInColour(ctx, tx, otherID, id); err != nil || differ {
		return err
	}
	// Keep the part that holds a spec read; if only this one has one, it wins.
	winner, loser := otherID, id
	if otherParser == 0 && parser > 0 {
		winner, loser = id, otherID
	}
	if _, err := tx.Exec(ctx, `UPDATE offers SET part_id=$1 WHERE part_id=$2`, winner, loser); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE build_selections SET part_id=$1 WHERE part_id=$2`, winner, loser); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM parts WHERE id=$1`, loser); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE parts SET model_key=$2 WHERE id=$1`, winner, k)
	return err
}
