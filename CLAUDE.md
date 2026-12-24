# specula

Go packages for looking at files in a terminal. Used by
[instrumenta](https://github.com/Maderaojen/instrumenta) and
lsgr (not public yet).

- This repository is public. No personal paths, host names or private addresses
  in files, commits or pull requests; test samples use made-up names. Commit
  with the noreply address; set it in a fresh clone and check it
  (`git config user.email`).
- `main` changes only through pull requests. Merge with
  `gh pr merge --merge --author-email <the noreply address>`.
- Nothing here knows the tool that uses it: a name, a language or a setting
  comes in through the API.
- Text people read is in `internal/msg/`, the same keys in every language.
- What comes from a file (names, content, errors that quote a path) goes
  through `preview.Clean` before it is shown.
- `scripts/check.sh` before every pull request; GitHub then runs the tests on all
  three systems.
- It builds and passes on Linux, macOS and Windows. Put what differs behind
  one function in a file with a build tag.
- Versions are semver tags. Other programs build against the exported names:
  change them only with a new minor version while on v0, a new major after v1.
