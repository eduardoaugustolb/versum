# Versum

Versum is a Bible reader for people who want to read the entire Bible at their own pace.
The web app offers reading and shareable links. The Android app keeps
content and progress available offline.

The first release covers magic-link authentication, progress synchronized
across devices, offline reading on Android, daily reminders, and
sharing of chapters and verses. There will be no feed, likes, ranking, or
social profile.

## Project status

The repository is in pre-alpha. The Go API implements the biblical catalog,
magic-link authentication, session lifecycle, retention/re-encryption jobs, and
data-subject rights endpoints; external frontend/email/legal launch prerequisites
are tracked in [auth-known-limitations.md](api/docs/auth-known-limitations.md).

## Structure

```text
api/             Go API, catalog, authentication, and outbox worker
bible/           versioned canonical biblical corpus and its generation tool
tools/vaultlint  Obsidian vault metadata and link checker
web/             online reader in Next.js (planned)
mobile/          Android app in React Native/Expo (planned)
infra/           local environment and deploy (planned)
Obsidian Vault/  project documentation
```

Clients will be independent projects. The Go API will publish the contract that
web and mobile consume.

## Documentation

The Obsidian vault holds the human documentation of the project:

- [Product](Obsidian%20Vault/PRD.md)
- [Architecture](Obsidian%20Vault/Docs/Architecture/_Index.md)
- [Decisions](Obsidian%20Vault/Docs/Decisions/_Index.md)
- [Rules](Obsidian%20Vault/Rules/_Index.md)
- [Plans](Obsidian%20Vault/Plans/_Index.md)

## Technical principles

- Go organizes the backend by feature, with use cases and adapters.
- PostgreSQL is the source of truth; Redis serves cache, rate limit, and short locks.
- Mobile records reading events locally and synchronizes them
  idempotently.
- Sessions, tokens, and personal data receive restrictive treatment from the start.

## Contributing

Read [CONTRIBUTING.md](CONTRIBUTING.md) before opening an issue or pull request.
Product and architecture changes must update the vault when they alter a
decision that will remain relevant.

Run `npm install` at the root once to install the Husky commit hooks
(they block AI agent co-authorship and run repository checks
before each commit).

## License

The code is released under the [MIT license](LICENSE).