# Build, install, test

## Install

- `sudo make install-global` installs `jm` and the app for every user of the computer. It **only copies files that are already built**, so root never compiles.
- `make build gui` builds them as the normal user.

## Build

- A build never opens or changes the user's real home.
- The app uses the project's icon.

## Tests

- **Unit and CLI tests** need no network and no Docker. Local servers stand in for GitHub, GitLab and private company servers.
- **View tests** render every page, check its breadcrumb and the calls it makes.
- **The end-to-end test** covers the whole chain on real sandboxes and leaves none behind.
- Tests never use the developer's own logins or home.
