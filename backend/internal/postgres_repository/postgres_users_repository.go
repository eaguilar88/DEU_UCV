package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/eaguilar88/deu/internal/entities"
	"github.com/eaguilar88/deu/internal/postgres_repository/models"
	"github.com/eaguilar88/deu/internal/postgres_repository/queries"
	"github.com/eaguilar88/deu/internal/users"
	"github.com/lib/pq"
	"go.uber.org/zap"
)

func (r *PostgresRepository) GetUserByUsername(ctx context.Context, username string) (*entities.User, error) {
	query, args, err := queries.GetUserByUsername(username).ToSql()
	if err != nil {
		return nil, err
	}

	stmt, err := r.db.PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()

	var user models.User
	err = stmt.QueryRowContext(ctx, args...).Scan(
		&user.ID,
		&user.Email,
		&user.FirstName,
		&user.LastName,
		&user.Password,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("%w: %w", users.ErrUserNotFound, err)
		}
		return nil, err
	}

	return newUserFromModel(user), nil
}

// IsEmailInUse reports whether any user already has emailAddr, ignoring case.
func (r *PostgresRepository) IsEmailInUse(ctx context.Context, emailAddr string) (bool, error) {
	query, args, err := queries.EmailInUse(emailAddr).ToSql()
	if err != nil {
		r.logger.Error("error formatting email in use query", zap.Error(err))
		return false, fmt.Errorf("database error: %w", err)
	}

	var inUse bool
	if err := r.db.QueryRowContext(ctx, query, args...).Scan(&inUse); err != nil {
		r.logger.Error("failed to check if email is in use", zap.Error(err))
		return false, fmt.Errorf("database error: %w", err)
	}
	return inUse, nil
}

// GetUserCredentialsByID returns the user with its password hash.
func (r *PostgresRepository) GetUserCredentialsByID(ctx context.Context, userID string) (*entities.User, error) {
	query, args, err := queries.GetUserCredentialsByID(userID).ToSql()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidQuery, err)
	}

	stmt, err := r.db.PrepareContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidQuery, err)
	}
	defer stmt.Close()

	var user models.User
	err = stmt.QueryRowContext(ctx, args...).Scan(
		&user.ID,
		&user.Email,
		&user.FirstName,
		&user.LastName,
		&user.Password,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("%w: %w", users.ErrUserNotFound, err)
		}
		return nil, err
	}

	return newUserFromModel(user), nil
}

// UpdateUserPassword stores a new password hash for the user.
func (r *PostgresRepository) UpdateUserPassword(ctx context.Context, userID, passwordHash string) error {
	query, args, err := queries.UpdateUserPassword(userID, passwordHash).ToSql()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidQuery, err)
	}

	stmt, err := r.db.PrepareContext(ctx, query)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidQuery, err)
	}
	defer stmt.Close()

	result, err := stmt.ExecContext(ctx, args...)
	if err != nil {
		return err
	}

	if affected, err := result.RowsAffected(); err != nil || affected == 0 {
		return fmt.Errorf("%w: %w", users.ErrUserNotFound, err)
	}

	return nil
}

func (r *PostgresRepository) GetUser(ctx context.Context, userID string) (*entities.User, error) {
	query, args, err := queries.GetUserByID(userID).ToSql()
	if err != nil {
		return nil, err
	}

	stmt, err := r.db.PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()

	var user models.User
	rows := stmt.QueryRowContext(ctx, args...)
	user, err = scanUser(rows)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: %w", users.ErrUserNotFound, err)
		}
		return nil, err
	}

	return newUserFromModel(user), nil
}

func (r *PostgresRepository) GetUsers(ctx context.Context, pageScope entities.PageScope) ([]entities.User, entities.PageScope, error) {
	query, args, err := queries.GetUsers(pageScope.PerPage, pageScope.Offset()).ToSql()
	if err != nil {
		return nil, entities.PageScope{}, err
	}

	stmt, err := r.db.PrepareContext(ctx, query)
	if err != nil {
		return nil, entities.PageScope{}, err
	}
	defer stmt.Close()

	rows, err := stmt.QueryContext(ctx, args...)
	if err != nil {
		return nil, entities.PageScope{}, err
	}
	defer rows.Close()

	var users []entities.User
	for rows.Next() {
		usr, err := scanUser(rows)
		if err != nil {
			return nil, entities.PageScope{}, fmt.Errorf("%w: %w", ErrScanError, err)
		}
		u := newUserFromModel(usr)
		users = append(users, *u)
	}
	pageScope.Count = len(users)
	return users, pageScope, nil
}

func (r *PostgresRepository) CreateUser(ctx context.Context, user entities.User) (int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return -1, err
	}
	defer tx.Rollback()

	userModel := newUserFromEntity(user, false)

	query, args, err := queries.InsertUser(userModel).ToSql()
	if err != nil {
		r.logger.Error("error formatting query", zap.Error(err))
		return -1, fmt.Errorf("database error: %w", err)
	}

	stmt, err := tx.PrepareContext(ctx, query)
	if err != nil {
		return -1, fmt.Errorf("database error: %w", err)
	}
	defer stmt.Close()

	var lastInsertedID int64
	err = stmt.QueryRowContext(ctx, args...).Scan(&lastInsertedID)
	if err != nil {
		if pgErr, ok := err.(*pq.Error); ok && pgErr.Code == pgErrorCodeUniqueViolation {
			r.logger.Error("error inserting user", zap.Error(err))
			return -1, fmt.Errorf("%w: %w", users.ErrUserAlreadyExists, err)
		}
		r.logger.Error("error inserting user", zap.Error(err))
		return -1, fmt.Errorf("database error: %w", err)
	}
	err = r.AddRoleToUser(
		ctx,
		tx,
		fmt.Sprintf("%d", lastInsertedID),
		entities.RoleIDFromName(user.Roles[0]),
	)
	if err != nil {
		return -1, fmt.Errorf("database error: %w", err)
	}

	if err := tx.Commit(); err != nil {
		r.logger.Error("error committing tx", zap.Error(err))
		return -1, err
	}

	return lastInsertedID, nil
}

// UpdateUser applies the changed profile fields and, when profilePic is given, replaces the
// user's live profile picture, in one transaction. A cédula or email already used by another
// user returns users.ErrUserAlreadyExists.
func (r *PostgresRepository) UpdateUser(ctx context.Context, userID string, changes entities.UserChanges, profilePic *entities.File) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if !changes.IsEmpty() {
		err := execExpectingRows(ctx, tx, queries.UpdateUserInfo(userID, changes), users.ErrUserNotFound)
		if err != nil {
			var pgErr *pq.Error
			if errors.As(err, &pgErr) && pgErr.Code == pgErrorCodeUniqueViolation {
				return fmt.Errorf("%w: %w", users.ErrUserAlreadyExists, err)
			}
			return err
		}
	}

	if profilePic != nil {
		replace := []sqlizer{
			queries.SoftDeleteFiles(entities.OwnerTypeUser, []string{userID}, "profile_picture"),
			queries.InsertFile([]models.File{newFileFromEntity(*profilePic)}),
		}
		for _, q := range replace {
			if err := execBuilder(ctx, tx, q); err != nil {
				return fmt.Errorf("failed to replace profile picture: %w", err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		r.logger.Error("error committing tx", zap.Error(err))
		return err
	}
	return nil
}

func (r *PostgresRepository) DeleteUser(ctx context.Context, userID string) error {
	query, args, err := queries.SoftDeleteUser(userID).ToSql()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidQuery, err)
	}

	stmt, err := r.db.PrepareContext(ctx, query)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidQuery, err)
	}
	defer stmt.Close()

	result, err := stmt.ExecContext(ctx, args...)
	if err != nil {
		return err
	}

	if affected, err := result.RowsAffected(); err != nil || affected == 0 {
		return fmt.Errorf("%w: %w", users.ErrUserNotFound, err)
	}

	return nil
}

func (r *PostgresRepository) GetUserRoles(ctx context.Context, userID string) ([]entities.UserRole, error) {
	query, args, err := queries.GetRolesByUserID(userID).ToSql()
	if err != nil {
		return nil, err
	}

	stmt, err := r.db.PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()

	rows, err := stmt.QueryContext(ctx, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	roles := make([]entities.UserRole, 0)
	for rows.Next() {
		var role entities.UserRole
		err = rows.Scan(&role.Name, &role.DomainType, &role.Faculty)
		if err != nil {
			return nil, err
		}
		roles = append(roles, role)
	}
	return roles, nil
}

// GetFacultyCoordinatorEmails returns the emails of the faculty_admin users assigned to faculty.
func (r *PostgresRepository) GetFacultyCoordinatorEmails(ctx context.Context, faculty entities.Faculty) ([]string, error) {
	return r.getEmailsByRole(ctx, entities.RoleNameFromID(entities.RoleFacultyAdmin), faculty)
}

// GetDEUAdminEmails returns the emails of every deu_admin user.
func (r *PostgresRepository) GetDEUAdminEmails(ctx context.Context) ([]string, error) {
	return r.getEmailsByRole(ctx, entities.RoleNameFromID(entities.RoleDeuAdmin), "")
}

func (r *PostgresRepository) getEmailsByRole(ctx context.Context, roleName string, faculty entities.Faculty) ([]string, error) {
	query, args, err := queries.GetEmailsByRole(roleName, faculty).ToSql()
	if err != nil {
		return nil, err
	}

	stmt, err := r.db.PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()

	rows, err := stmt.QueryContext(ctx, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	emails := make([]string, 0)
	for rows.Next() {
		var address string
		if err := rows.Scan(&address); err != nil {
			return nil, err
		}
		emails = append(emails, address)
	}
	return emails, rows.Err()
}

func (r *PostgresRepository) GetProviderCodeByUserID(ctx context.Context, userID string) (string, error) {
	query, args, err := queries.GetProviderCodeByUserID(userID).ToSql()
	if err != nil {
		return "", err
	}

	stmt, err := r.db.PrepareContext(ctx, query)
	if err != nil {
		return "", err
	}
	defer stmt.Close()

	var code string
	err = stmt.QueryRowContext(ctx, args...).Scan(&code)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", nil
		}
		return "", err
	}
	return code, nil
}

func (r *PostgresRepository) AddRoleToUser(ctx context.Context, tx *sql.Tx, userID string, role int) error {
	query, args, err := queries.AddRoleToUser(userID, role).ToSql()
	if err != nil {
		return err
	}
	if tx != nil {
		return prepareAndExecute(ctx, tx, query, args, r.logger)
	}
	return prepareAndExecute(ctx, r.db, query, args, r.logger)
}

func (r *PostgresRepository) UpdateUserRole(ctx context.Context, userID, fromRole, toRole string) error {
	return updateUserRole(ctx, r.db, userID, fromRole, toRole)
}

// updateUserRole replaces fromRole with toRole for the user, on p (the database or a transaction).
func updateUserRole(ctx context.Context, p preparer, userID, fromRole, toRole string) error {
	query, args, err := queries.UpdateUserRole(userID, fromRole, toRole).ToSql()
	if err != nil {
		return err
	}
	stmt, err := p.PrepareContext(ctx, query)
	if err != nil {
		return err
	}
	defer stmt.Close()
	result, err := stmt.ExecContext(ctx, args...)
	if err != nil {
		return err
	}
	// No row means the user does not hold fromRole, so nothing was updated.
	if affected, err := result.RowsAffected(); err != nil || affected == 0 {
		return fmt.Errorf("%w: user %s, role %s: %w", users.ErrUserRoleNotFound, userID, fromRole, err)
	}
	return nil
}

func (r *PostgresRepository) GetUsersByCoursePeriodID(ctx context.Context, periodID string) ([]entities.User, error) {
	query, args, err := queries.GetUsersByCoursePeriodID(periodID).ToSql()
	if err != nil {
		return nil, err
	}

	stmt, err := r.db.PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()

	rows, err := stmt.QueryContext(ctx, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []entities.User
	for rows.Next() {
		result := models.User{}
		err = rows.Scan(
			&result.ID,
			&result.CI,
			&result.FirstName,
			&result.LastName,
		)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrScanError, err)
		}
		u := newUserFromModel(result)
		users = append(users, *u)
	}
	return users, nil
}

func prepareAndExecute(
	ctx context.Context,
	p preparer,
	query string,
	args []interface{},
	log *zap.Logger,
) error {
	stmt, err := p.PrepareContext(ctx, query)
	if err != nil {
		log.Error("error preparing", zap.Error(err))
		return err
	}
	defer stmt.Close()

	_, err = stmt.ExecContext(ctx, args...)
	if err != nil {
		log.Error("error executing", zap.Error(err))
		return fmt.Errorf("database error: %w", err)
	}
	return nil
}

func scanUser(row scannable) (models.User, error) {
	result := models.User{}
	err := row.Scan(
		&result.ID,
		&result.CI,
		&result.Email,
		&result.FirstName,
		&result.LastName,
		&result.DateOfBirth,
		&result.Gender,
		&result.EducationLevel,
		&result.Address,
		&result.CreatedAt,
		&result.ProviderCode,
	)

	return result, err
}

func newUserFromEntity(user entities.User, isUpdate bool) models.User {
	ci, err := strconv.Atoi(user.CI)
	if err != nil {
		ci = 0
	}
	model := models.User{
		ID:        user.ID,
		CI:        ci,
		Email:     user.Email,
		FirstName: user.FirstName,
		LastName:  user.LastName,
		DateOfBirth: sql.NullString{
			String: user.DateOfBirth,
			Valid:  true,
		},
		Gender: sql.NullString{
			String: user.Gender,
			Valid:  true,
		},
		EducationLevel: user.EducationLevel,
		Address: sql.NullString{
			String: user.Address,
			Valid:  true,
		},
		Password:  user.Password,
		CreatedAt: time.Now().String(),
		UpdatedAt: time.Now().String(),
	}
	if isUpdate {
		model.CreatedAt = user.CreatedAt
	}
	return model
}

func newUserFromModel(user models.User) *entities.User {
	entity := &entities.User{
		ID:             user.ID,
		CI:             fmt.Sprintf("%d", user.CI),
		Email:          user.Email,
		FirstName:      user.FirstName,
		LastName:       user.LastName,
		EducationLevel: user.EducationLevel,
		Password:       user.Password,
		CreatedAt:      user.CreatedAt,
	}

	if user.Gender.Valid {
		entity.Gender = user.Gender.String
	}
	if user.Address.Valid {
		entity.Address = user.Address.String
	}

	if user.DateOfBirth.Valid {
		entity.DateOfBirth = user.DateOfBirth.String
	}

	if user.ProviderCode.Valid {
		entity.ProviderCode = user.ProviderCode.String
	}

	entity.SetAge()
	return entity
}
