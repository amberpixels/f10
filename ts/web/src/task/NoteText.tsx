import { LinkedText } from "./Document";
import { MoveText } from "./links";

/**
 * NoteText is a line a person wrote, with each task it names as a link. Only ids
 * with the prefix of own are links, because a person also writes UTF-8. With
 * addresses, each web address is one too.
 */
export function NoteText({ text, project, own, addresses }: { text: string; project: string; own: string; addresses?: boolean }) {
  const prefix = /^(.+-)T?\d+$/i.exec(own)?.[1].toUpperCase();
  return (
    <MoveText
      text={text}
      project={project}
      only={(id) => !!prefix && id.replace(/T?\d+$/, "") === prefix}
      draw={addresses ? (words) => <LinkedText text={words} /> : undefined}
    />
  );
}
