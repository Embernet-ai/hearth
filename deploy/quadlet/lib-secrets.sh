# Sourced by install.sh (and by test-install-guard.sh). Secrets are made once and never overwritten.

secret() { # name, value-command: make the secret once and never overwrite it
  if podman secret inspect "$1" >/dev/null 2>&1; then return; fi
  printf '%s' "$2" | podman secret create "$1" - >/dev/null
}

# hearth-encryption-key seals Google and Microsoft tokens, mailbox passwords and chat webhooks in the database. A new key over a database that already holds data
# sealed with the old one would start and then fail feature by feature, so when the data volume already exists and the key is gone this refuses to make one and says
# what to restore (bead 223cb0). A first install, with no data volume yet, makes it; a re-run that still has the key keeps it.
make_encryption_key() {
  if podman secret inspect hearth-encryption-key >/dev/null 2>&1; then return; fi
  if podman volume exists hearth-postgres >/dev/null 2>&1; then
    echo "hearth-encryption-key is missing, but the data volume hearth-postgres already exists: a new key could not open what Hearth sealed with the old one." >&2
    echo "Restore the podman secret hearth-encryption-key from where you kept it (podman secret create hearth-encryption-key <file>), then run install.sh again." >&2
    return 1
  fi
  secret hearth-encryption-key "$(openssl rand -base64 32)"
}
