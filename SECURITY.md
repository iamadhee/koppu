# Security

## Report a problem

Do not open a public issue for a security problem. On GitHub, open the **Security** tab of this repository and select **Report a vulnerability**. Only the maintainer can read the report.

Only the newest version gets security corrections.

## What Koppu protects

- A request cannot leave the configured folders, also not through a symbolic link.
- Each request checks the access of the user to the folder.
- Passwords are stored as argon2id hashes, and sessions as SHA-256 hashes.
- A name or an address gets 8 login attempts in one minute.
- A share link has a random address with 130 bits. It opens only its file or folder, also if there is a symbolic link in the folder. A visitor can never change or delete a file.
- WebDAV accepts only a name and a password. It does not accept the session of the web app.
- A file from a folder cannot run scripts with the session of the user.
- A film goes to ffmpeg as an open file. ffmpeg gets no path, and a harmful file cannot make it open a different file or an address on the network.
- One person, or one share link, can have 8 open films. The number of conversions at the same time has a limit too.
- The Docker images run without root rights.

## What you must do

- **Use HTTPS.** Without it, other people on the network can read your password and your files.
- **Keep the login on.** With `KOPPU_AUTH=none`, each person who can reach the server has full access. A harmful web page in your browser can possibly also reach it. Use this mode only on a private network, behind a proxy that has its own login.
- **Set the proxy address.** Behind a proxy, set `auth.proxy.trusted`. If not, all users have the same address, and a person who guesses passwords can lock all users out.
- **Know who can share.** Each user can make a link to each file that the user can read. To prevent this, set `KOPPU_SHARE_LINKS=off`.
- **Keep the data directory private.** It has the addresses of the share links.
- **Do not put one folder in a different one.** Access to the outer folder gives access to the inner folder.
- **Use the small image if you do not trust the uploaded videos.** The standard image opens them with ffmpeg. A visitor with a share link can also start a conversion. To prevent this, set `KOPPU_CONVERT_VIDEO=off`.
