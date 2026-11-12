#!/usr/bin/env bash
# Nightly SQLite backup → Azure Blob. Install on the VM:
#   sudo cp deploy/backup.sh /usr/local/bin/tetra-backup && sudo chmod +x /usr/local/bin/tetra-backup
#   echo '30 2 * * * root /usr/local/bin/tetra-backup >> /var/log/tetra-backup.log 2>&1' | sudo tee /etc/cron.d/tetra-backup
# Requires: az CLI, VM managed identity with "Storage Blob Data Contributor" on the account.
set -euo pipefail
ACCOUNT="${TETRA_BACKUP_ACCOUNT:?set TETRA_BACKUP_ACCOUNT}"
CONTAINER="${TETRA_BACKUP_CONTAINER:-sqlite}"
VOLUME="${TETRA_VOLUME:-tetra_app_data}"
OUT=/var/backups/tetra
TS=$(date -u +%Y%m%dT%H%M%SZ)
mkdir -p "$OUT"
docker run --rm -v "$VOLUME":/data -v "$OUT":/out alpine:3 \
  sh -c "apk add -q sqlite && sqlite3 /data/tetra.db \".backup '/out/tetra-$TS.db'\""
gzip "$OUT/tetra-$TS.db"
az login --identity >/dev/null
az storage blob upload --auth-mode login --account-name "$ACCOUNT" -c "$CONTAINER" \
  -n "tetra-$TS.db.gz" -f "$OUT/tetra-$TS.db.gz" --tier Cool --overwrite false
find "$OUT" -name 'tetra-*.db.gz' -mtime +7 -delete
echo "backup ok: tetra-$TS.db.gz"
