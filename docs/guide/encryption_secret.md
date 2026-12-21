# Using a Server Secret File

The server secret file holds a random 256-bit key that the server uses
to sign the state of elicitation requests. A tool uses elicitation to
ask the user for input, such as a confirmation, before the tool
completes; the server signs the `requestState` value it hands to the
client so that a client cannot forge or alter the user's answers. See
[Elicitation](../developers/mcp-protocol.md#elicitation) for details.

The server never creates the secret file; you must generate the file
yourself. Without the file, the server still starts, but tools cannot
ask for form input; tools can still send the user to a URL when the
client supports URL mode.

## Locating the Secret File

The server reads the secret file from the first of the following
locations that is set:

1. The `PGEDGE_SECRET_FILE` environment variable.
2. The `secret_file` option in the configuration file.
3. The `/etc/pgedge/postgres-mcp.secret` file, if that file exists.
4. The `postgres-mcp.secret` file in the directory that holds the
   server binary.

## Creating the Secret File

The secret file contains 32 random bytes, encoded as base64. In the
following example, the `openssl` command generates the key under a
`umask` that keeps other users out from the start, and the `chmod`
command corrects the mode of a file that already existed:

```bash
(umask 077; openssl rand -base64 32 > /etc/pgedge/postgres-mcp.secret)
chmod 600 /etc/pgedge/postgres-mcp.secret
```

Create the file as the user that runs the server, or change the owner
of the file to that user with `chown`.

## Startup Behaviour

The server checks the secret file at startup and reports the result on
`stderr`. The server handles each case as follows:

- When the file loads, the server enables both form and URL mode
  elicitation.
- When no file exists at the default locations, the server starts with
  form mode elicitation disabled.
- When `secret_file` or `PGEDGE_SECRET_FILE` names a file that does not
  exist, the server logs a warning and starts with form mode disabled.
- When the file exists but group or other users can read or write it,
  the server refuses to start.
- When the file does not hold exactly 32 bytes of base64-encoded data,
  the server refuses to start.

In the following example, the server refuses to start because the
secret file permissions are too open:

```
ERROR: failed to load secret file: insecure permissions on secret file
/etc/pgedge/postgres-mcp.secret: 0644 (expected 0600 or stricter);
run: chmod 600 /etc/pgedge/postgres-mcp.secret
```

## Security Considerations

Protect the secret file as you would a private key. Follow these
practices when you manage the file:

- Set the file permissions to `0600` so that only the owner can read
  the file.
- Never commit the secret file to version control.
- Store the secret file separately from the configuration files.
- Use the same secret file on every server instance behind a load
  balancer, so that any instance can verify a `requestState` value
  another instance issued.

To rotate the key, replace the file contents and restart the server.
Rotation invalidates any `requestState` value issued under the old key;
a client that retries with such a value receives an error, and the user
must repeat the tool call. The server keeps no other data under the key,
so you do not need to back up the file.
