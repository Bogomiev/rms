package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/lib/pq"
	"rms/internal/domain/models"
	"rms/internal/storage"
)

func personnelError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return storage.ErrNotFound
	}
	if isErrorPg(err, ERR_ForeignKeyViolation) || isErrorPg(err, ERR_UniqueViolation) {
		return storage.ErrConflict
	}
	if isErrorPg(err, "23514") || isErrorPg(err, "22001") {
		return storage.ErrInvalid
	}
	return err
}
func affected(result sql.Result, err error) error {
	if err != nil {
		return personnelError(err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return storage.ErrNotFound
	}
	return nil
}

// roleColumns are the columns of a role with its applications (r — the roles, grouped by r.id).
const roleColumns = "r.id,r.name,r.title,r.description,COALESCE(array_agg(ra.app ORDER BY ra.app) FILTER (WHERE ra.app IS NOT NULL),'{}')"

func scanRoles(rows *sql.Rows) ([]models.Role, error) {
	defer rows.Close()
	out := []models.Role{}
	for rows.Next() {
		var v models.Role
		if err := rows.Scan(&v.ID, &v.Name, &v.Title, &v.Description, pq.Array(&v.Apps)); err != nil {
			return nil, err
		}
		if v.Apps == nil {
			v.Apps = []string{}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Storage) Roles(ctx context.Context, page models.UserPage) ([]models.Role, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+roleColumns+" FROM roles r LEFT JOIN role_apps ra ON ra.role_id=r.id GROUP BY r.id ORDER BY r.id LIMIT $1 OFFSET $2", page.Limit, page.Offset)
	if err != nil {
		return nil, err
	}
	return scanRoles(rows)
}
func (s *Storage) Role(ctx context.Context, id int64) (models.Role, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+roleColumns+" FROM roles r LEFT JOIN role_apps ra ON ra.role_id=r.id WHERE r.id=$1 GROUP BY r.id", id)
	if err != nil {
		return models.Role{}, err
	}
	list, err := scanRoles(rows)
	if err != nil {
		return models.Role{}, err
	}
	if len(list) == 0 {
		return models.Role{}, storage.ErrNotFound
	}
	return list[0], nil
}
func (s *Storage) AddRole(ctx context.Context, in models.RoleInput) (int64, error) {
	return s.writeRole(ctx, 0, in)
}
func (s *Storage) SaveRole(ctx context.Context, id int64, in models.RoleInput) error {
	_, err := s.writeRole(ctx, id, in)
	return err
}

// writeRole adds a role (id 0) or changes one; the applications are replaced when given.
func (s *Storage) writeRole(ctx context.Context, id int64, in models.RoleInput) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if id == 0 {
		err = tx.QueryRowContext(ctx, "INSERT INTO roles(name,title,description) VALUES($1,$2,$3) RETURNING id", in.Name, in.Title, in.Description).Scan(&id)
	} else {
		err = affected(tx.ExecContext(ctx, "UPDATE roles SET name=$2,title=$3,description=$4 WHERE id=$1", id, in.Name, in.Title, in.Description))
	}
	if err != nil {
		return 0, personnelError(err)
	}
	if in.Apps != nil {
		if _, err = tx.ExecContext(ctx, "DELETE FROM role_apps WHERE role_id=$1", id); err != nil {
			return 0, personnelError(err)
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO role_apps(role_id,app) SELECT $1,unnest($2::text[]) ON CONFLICT DO NOTHING", id, pq.Array(*in.Apps)); err != nil {
			return 0, personnelError(err)
		}
	}
	return id, personnelError(tx.Commit())
}

// UserHasApp reports whether a role of the position of the user opens the application.
func (s *Storage) UserHasApp(ctx context.Context, user int64, app string) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users u JOIN position_roles pr ON pr.position_id=u.position
 JOIN role_apps ra ON ra.role_id=pr.role_id WHERE u.id=$1 AND ra.app=$2)`, user, app).Scan(&ok)
	return ok, err
}
func (s *Storage) DeleteRole(ctx context.Context, id int64) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM roles WHERE id=$1", id))
}
func (s *Storage) Positions(ctx context.Context, page models.UserPage) ([]models.Position, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.id,p.name,p.title,p.seller_selection_available,p.store_selection_available,p.store_selection_required,COALESCE(json_agg(json_build_object('id',r.id,'name',r.name) ORDER BY r.id) FILTER(WHERE r.id IS NOT NULL),'[]') FROM positions p LEFT JOIN position_roles pr ON pr.position_id=p.id LEFT JOIN roles r ON r.id=pr.role_id GROUP BY p.id ORDER BY p.id LIMIT $1 OFFSET $2`, page.Limit, page.Offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Position{}
	for rows.Next() {
		var v models.Position
		var data []byte
		if err = rows.Scan(&v.ID, &v.Name, &v.Title, &v.SellerSelectionAvailable, &v.StoreSelectionAvailable, &v.StoreSelectionRequired, &data); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(data, &v.Roles); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Storage) Position(ctx context.Context, id int64) (models.Position, error) {
	var v models.Position
	err := s.db.QueryRowContext(ctx, "SELECT id,name,title,seller_selection_available,store_selection_available,store_selection_required FROM positions WHERE id=$1", id).Scan(&v.ID, &v.Name, &v.Title, &v.SellerSelectionAvailable, &v.StoreSelectionAvailable, &v.StoreSelectionRequired)
	if err != nil {
		return v, personnelError(err)
	}
	v.Roles, err = s.positionRoles(ctx, id)
	return v, err
}

// positionRoles are the roles of a position with their applications (the signed-in user gets them).
func (s *Storage) positionRoles(ctx context.Context, id int64) ([]models.Role, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+roleColumns+" FROM roles r JOIN position_roles pr ON pr.role_id=r.id LEFT JOIN role_apps ra ON ra.role_id=r.id WHERE pr.position_id=$1 GROUP BY r.id ORDER BY r.id", id)
	if err != nil {
		return nil, err
	}
	return scanRoles(rows)
}
func (s *Storage) AddPosition(ctx context.Context, in models.PositionInput) (int64, error) {
	return s.writePosition(ctx, 0, in)
}
func (s *Storage) SavePosition(ctx context.Context, id int64, in models.PositionInput) error {
	_, err := s.writePosition(ctx, id, in)
	return err
}
func (s *Storage) writePosition(ctx context.Context, id int64, in models.PositionInput) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if id == 0 {
		err = tx.QueryRowContext(ctx, "INSERT INTO positions(name,store_selection_available,store_selection_required,seller_selection_available,title) VALUES($1,$2,$3,$4,$5) RETURNING id", in.Name, in.StoreSelectionAvailable, in.StoreSelectionRequired, in.SellerSelectionAvailable, in.Title).Scan(&id)
	} else {
		err = affected(tx.ExecContext(ctx, "UPDATE positions SET name=$2,store_selection_available=$3,store_selection_required=$4,seller_selection_available=$5,title=$6 WHERE id=$1", id, in.Name, in.StoreSelectionAvailable, in.StoreSelectionRequired, in.SellerSelectionAvailable, in.Title))
	}
	if err != nil {
		return 0, personnelError(err)
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM position_roles WHERE position_id=$1", id); err != nil {
		return 0, err
	}
	var adminID int64
	for _, role := range in.RoleIDs {
		var name string
		if err = tx.QueryRowContext(ctx, "SELECT name FROM roles WHERE id=$1", role).Scan(&name); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return 0, storage.ErrConflict
			}
			return 0, personnelError(err)
		}
		if name == "admin" {
			adminID = role
		}
	}
	if adminID != 0 {
		in.RoleIDs = []int64{adminID}
	}
	for _, role := range in.RoleIDs {
		if _, err = tx.ExecContext(ctx, "INSERT INTO position_roles(position_id,role_id) VALUES($1,$2)", id, role); err != nil {
			return 0, personnelError(err)
		}
	}
	return id, personnelError(tx.Commit())
}
func (s *Storage) DeletePosition(ctx context.Context, id int64) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM positions WHERE id=$1", id))
}
func (s *Storage) UserByID(ctx context.Context, id int64) (models.UserDetails, error) {
	var v models.UserDetails
	err := s.db.QueryRowContext(ctx, "SELECT u.id,u.name,u.user_token,u.is_admin,u.position,COALESCE(NULLIF(p.title,''),p.name),COALESCE(p.seller_selection_available,FALSE),COALESCE(p.store_selection_available,FALSE),COALESCE(p.store_selection_required,FALSE),u.login_blocked_until,u.owner_id FROM users u LEFT JOIN positions p ON p.id=u.position WHERE u.id=$1", id).Scan(&v.ID, &v.Name, &v.UserToken, &v.IsAdmin, &v.Position, &v.PositionName, &v.SellerSelectionAvailable, &v.StoreSelectionAvailable, &v.StoreSelectionRequired, &v.LoginBlockedUntil, &v.OwnerID)
	if err != nil {
		return v, personnelError(err)
	}
	v.Roles = []models.Role{}
	if v.Position != nil {
		v.Roles, err = s.positionRoles(ctx, *v.Position)
	}
	return v, err
}
func (s *Storage) AddUserWithPosition(ctx context.Context, in models.UserInput) (int64, error) {
	var err error
	in, err = s.normalizeUserPosition(ctx, in)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.db.QueryRowContext(ctx, "INSERT INTO users(name,user_token,password,is_admin,position,login_blocked_until,owner_id,pin_secret,badge) VALUES($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),$9) RETURNING id", in.Name, in.UserToken, in.Password, in.IsAdmin, in.Position, in.LoginBlockedUntil, in.OwnerID, in.PinSecret, in.Badge).Scan(&id)
	return id, personnelError(err)
}
func (s *Storage) SaveUser(ctx context.Context, id int64, in models.UserInput) error {
	var err error
	in, err = s.normalizeUserPosition(ctx, in)
	if err != nil {
		return err
	}
	return affected(s.db.ExecContext(ctx, "UPDATE users SET name=$2,user_token=$3,password=CASE WHEN $4='' THEN password ELSE $4 END,pin_secret=CASE WHEN $4='' THEN pin_secret ELSE NULLIF($9,'') END,is_admin=$5,position=$6,login_blocked_until=$7,owner_id=$8,updated_at=NOW() WHERE id=$1", id, in.Name, in.UserToken, in.Password, in.IsAdmin, in.Position, in.LoginBlockedUntil, in.OwnerID, in.PinSecret))
}

// UserPinSecret returns the sealed PIN of a user; "" — unknown.
func (s *Storage) UserPinSecret(ctx context.Context, id int64) (string, error) {
	var v sql.NullString
	err := s.db.QueryRowContext(ctx, "SELECT pin_secret FROM users WHERE id=$1", id).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", storage.ErrNotFound
	}
	return v.String, err
}

// SetUserCredentials replaces the token and (or) the PIN of a user — "" keeps it (the failed logins are forgotten).
func (s *Storage) SetUserCredentials(ctx context.Context, id int64, token, hash, secret string) error {
	return personnelError(affected(s.db.ExecContext(ctx, `UPDATE users SET user_token=COALESCE(NULLIF($2,''),user_token),
 password=COALESCE(NULLIF($3,''),password), pin_secret=CASE WHEN $3='' THEN pin_secret ELSE NULLIF($4,'') END,
 login_failures=0, updated_at=NOW() WHERE id=$1`, id, token, hash, secret)))
}
func (s *Storage) DeleteUser(ctx context.Context, id int64) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM users WHERE id=$1", id))
}

func (s *Storage) normalizeUserPosition(ctx context.Context, in models.UserInput) (models.UserInput, error) {
	if in.IsAdmin {
		var id int64
		err := s.db.QueryRowContext(ctx, "SELECT id FROM positions WHERE name='admin'").Scan(&id)
		if err != nil {
			return in, personnelError(err)
		}
		in.Position = &id
	} else if in.Position != nil {
		var name string
		err := s.db.QueryRowContext(ctx, "SELECT name FROM positions WHERE id=$1", *in.Position).Scan(&name)
		if err != nil {
			return in, personnelError(err)
		}
		in.IsAdmin = name == "admin"
	}
	return in, nil
}

// UserOwner is the owner (franchise) the user manages in «АРМ УФ» with its name; 0 — none given.
func (s *Storage) UserOwner(ctx context.Context, user int64) (int64, string, error) {
	var id int64
	var name string
	err := s.db.QueryRowContext(ctx, "SELECT COALESCE(o.id,0),COALESCE(o.name,'') FROM users u LEFT JOIN store_owners o ON o.id=u.owner_id WHERE u.id=$1", user).Scan(&id, &name)
	return id, name, personnelError(err)
}

// FranchiseOwners are the owners that are franchises, by name.
func (s *Storage) FranchiseOwners(ctx context.Context) ([]models.FranchiseOwner, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name FROM store_owners WHERE franchise ORDER BY name,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.FranchiseOwner{}
	for rows.Next() {
		var v models.FranchiseOwner
		if err = rows.Scan(&v.ID, &v.Name); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// StoreOwner is the owner of a store (0 — none).
func (s *Storage) StoreOwner(ctx context.Context, store string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, "SELECT COALESCE(owner_id,0) FROM stores WHERE id=$1::uuid", store).Scan(&id)
	return id, personnelError(err)
}
