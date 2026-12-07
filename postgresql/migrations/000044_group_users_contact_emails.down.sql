-- Restaura los correos generados que 000044 reemplazó por el correo de contacto del grupo.
UPDATE deu.users u
SET
  email = b.previous_email,
  updated_at = NOW ()
FROM
  deu.group_users_email_backup b
WHERE
  u.id = b.user_id;

DROP TABLE IF EXISTS deu.group_users_email_backup;
