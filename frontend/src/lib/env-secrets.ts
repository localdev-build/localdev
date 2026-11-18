const SECRET_NAME = /(_KEY|_TOKEN)$|PASSWORD|PASSWD|SECRET|CREDENTIAL|PRIVATE_?KEY/i;
// The password of a connection string: postgres://user:password@host/db
const URL_WITH_PASSWORD = /:\/\/[^/\s:@]+:[^/\s@]+@/;

// looksSecret reports a variable whose value shouldn't be on screen until asked for.
export function looksSecret(name: string, value: string): boolean {
  return SECRET_NAME.test(name) || URL_WITH_PASSWORD.test(value);
}
