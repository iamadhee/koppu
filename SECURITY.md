# Security

## Report a problem

Do not open a public issue for a security problem. On GitHub, open the **Security** tab of this repository and select **Report a vulnerability**. Only the maintainer can read the report.

Only the newest version gets security corrections.

## What Koppu protects

- A request cannot leave the configured folders, also not through a symbolic link.
- Each request checks the access of the user to the folder.
- Passwords are stored as argon2id hashes, and sessions as SHA-256 hashes.
- A name or an address gets 8 login attempts in one minute.
- A file from a folder cannot run scripts with the session of the user.
- The Docker images run without root rights.

## What you must do

- **Use HTTPS.** Without it, other people on the network can read your password and your files.
- **Keep the login on.** With `KOPPU_AUTH=none`, each person who can reach the server has full access. A harmful web page in your browser can possibly also reach it. Use this mode only on a private network, behind a proxy that has its own login.
- **Set the proxy address.** Behind a proxy, set `auth.proxy.trusted`. If not, all users have the same address, and a person who guesses passwords can lock all users out.
- **Do not put one folder in a different one.** Access to the outer folder gives access to the inner folder.
- **Use the small image if you do not trust the uploaded videos.** The standard image opens them with ffmpeg.
