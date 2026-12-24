// What the administrator chose about their account: the name shown in the
// header and the place the file manager opens with. It comes with the session
// status and changes on the account page.
let name = $state('');
let folder = $state('');

export function displayName(): string {
  return name;
}

export function startFolder(): string {
  return folder;
}

export function adoptProfile(displayName: string, startFolder: string): void {
  name = displayName;
  folder = startFolder;
}
