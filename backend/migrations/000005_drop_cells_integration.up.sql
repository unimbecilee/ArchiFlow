-- Retrait de l'intégration Pydio Cells : tables du pont d'archivage / webhooks et comptes liés.
-- pydio_password_enc contenait le mot de passe chiffré de l'utilisateur (connexion unique) : supprimé.
DROP TABLE IF EXISTS pydio_webhook_logs;
DROP TABLE IF EXISTS pydio_archive_requests;
DROP TABLE IF EXISTS pydio_document_sync;
DROP TABLE IF EXISTS archives_requests;
ALTER TABLE users DROP COLUMN IF EXISTS pydio_user_id;
ALTER TABLE users DROP COLUMN IF EXISTS pydio_password_enc;
