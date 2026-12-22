// The logic of Contacts (row 4 of the Calendar canvas): the letter groups, the list with its letters, and who is a colleague.
import type { Contact } from "./api";

/** The letter switcher's groups, A–D to U–Z. */
export const groups = ["ABCD", "EFGH", "IJKL", "MNOP", "QRST", "UVWXYZ"].map((ls) => ({ label: `${ls[0]}–${ls[ls.length - 1]}`, letters: ls }));

/** The letter a contact is listed under: the first letter of the name without accents, # for anything else. */
export function letterOf(name: string): string {
  const l = name.trim().normalize("NFD").replace(/[\u0300-\u036f]/g, "")[0]?.toUpperCase() ?? "";
  return /[A-Z]/.test(l) ? l : "#";
}

/** The group a letter is in; # goes with the first. */
export const groupOf = (letter: string) => Math.max(0, groups.findIndex((g) => g.letters.includes(letter)));

/** The list as the page shows it: by name, each row with the letter heading it starts (empty when it continues one). */
export function lettered(cs: Contact[]): { contact: Contact; letter: string }[] {
  const sorted = [...cs].sort((a, b) => a.name.localeCompare(b.name, "en", { sensitivity: "base" }));
  let last = "";
  return sorted.map((contact) => {
    const l = letterOf(contact.name);
    const letter = l !== last ? l : "";
    last = l;
    return { contact, letter };
  });
}

/** The domain of an address, lower case. */
export const domainOf = (addr: string) => addr.split("@")[1]?.toLowerCase() ?? "";

/** A colleague: a contact with an address at the person's own domain. */
export const colleague = (c: Pick<Contact, "emails">, user: string) =>
  !!domainOf(user) && (c.emails ?? []).some((e) => domainOf(e) === domainOf(user));

/** "10 people, 3 of them colleagues", "1 person". */
export function countLine(cs: Contact[], user: string): string {
  const n = cs.length;
  const c = cs.filter((x) => colleague(x, user)).length;
  const people = n === 1 ? "1 person" : `${n} people`;
  return c ? `${people}, ${c === n ? (n === 1 ? "a colleague" : "all colleagues") : `${c} of them ${c === 1 ? "a colleague" : "colleagues"}`}` : people;
}

/** The second line of a row: "Company · address", leaving out what is missing. */
export const rowLine = (c: Contact) => [c.organization, c.emails?.[0]].filter(Boolean).join(" · ");

/** Lines of a field that holds one value per line, trimmed, without empty ones. */
export const lines = (v: string) => v.split(/[\n,;]/).map((x) => x.trim()).filter(Boolean);
