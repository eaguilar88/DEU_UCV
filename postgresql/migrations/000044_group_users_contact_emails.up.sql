-- Reemplaza los correos generados (<nombre_grupo>@extension.ucv.ve) de los usuarios group_admin
-- por el correo de contacto del grupo registrado en deu.contacts, para que el grupo inicie sesión
-- con el mismo correo con el que se le contacta. Los correos previos se guardan en
-- deu.group_users_email_backup para que el down pueda restaurarlos.
CREATE TABLE
  deu.group_users_email_backup (
    user_id INTEGER PRIMARY KEY NOT NULL REFERENCES deu.users (id) ON DELETE CASCADE,
    previous_email VARCHAR NOT NULL,
    created_at TIMESTAMP DEFAULT NOW ()
  );

-- Un candidato por usuario: el primer correo de contacto (menor id) de su grupo.
CREATE TEMP TABLE group_user_email_candidates AS
SELECT DISTINCT
  ON (u.id) u.id AS user_id,
  g.id AS group_id,
  u.email AS previous_email,
  LOWER(TRIM(c.contact_value)) AS new_email
FROM
  deu.users u
  JOIN deu.user_roles ur ON ur.user_id = u.id
  AND ur.deleted_at IS NULL
  JOIN deu.roles r ON r.id = ur.role_id
  AND r.name = 'group_admin'
  JOIN deu.extension_groups g ON g.user_id = u.id
  AND g.deleted_at IS NULL
  JOIN deu.contacts c ON c.owner_type = 'group'
  AND c.owner_id = g.id
  AND c.contact_type = 'email'
  AND c.deleted_at IS NULL
  AND TRIM(c.contact_value) <> ''
WHERE
  u.deleted_at IS NULL
  AND u.email LIKE '%@extension.ucv.ve'
ORDER BY
  u.id,
  c.id;

-- Se omiten (y se avisa) los correos repetidos entre candidatos o que ya usa otro usuario.
CREATE TEMP TABLE group_user_email_skipped AS
SELECT
  cand.*
FROM
  group_user_email_candidates cand
WHERE
  (
    SELECT
      COUNT(*)
    FROM
      group_user_email_candidates o
    WHERE
      o.new_email = cand.new_email
  ) > 1
  OR EXISTS (
    SELECT
      1
    FROM
      deu.users u
    WHERE
      LOWER(u.email) = cand.new_email
      AND u.id <> cand.user_id
  );

DO $$
DECLARE
  s RECORD;
BEGIN
  FOR s IN SELECT * FROM group_user_email_skipped ORDER BY user_id LOOP
    RAISE NOTICE 'usuario % (grupo %) conserva el correo %: % ya está en uso o se repite entre grupos',
      s.user_id, s.group_id, s.previous_email, s.new_email;
  END LOOP;
END $$;

INSERT INTO
  deu.group_users_email_backup (user_id, previous_email)
SELECT
  cand.user_id,
  cand.previous_email
FROM
  group_user_email_candidates cand
WHERE
  NOT EXISTS (
    SELECT
      1
    FROM
      group_user_email_skipped s
    WHERE
      s.user_id = cand.user_id
  );

UPDATE deu.users u
SET
  email = cand.new_email,
  updated_at = NOW ()
FROM
  group_user_email_candidates cand
  JOIN deu.group_users_email_backup b ON b.user_id = cand.user_id
WHERE
  u.id = cand.user_id;

DROP TABLE group_user_email_skipped;

DROP TABLE group_user_email_candidates;
