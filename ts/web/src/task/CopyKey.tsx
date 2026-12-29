import { useEffect, useState } from "preact/hooks";

import { IconButton } from "../kit/Button";

/** CopyKey puts text on the clipboard. It is left out where the browser gives none, as on a page over plain http. */
export function CopyKey({ text, label }: { text: string; label: string }) {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const t = setTimeout(() => setCopied(false), 2000);
    return () => clearTimeout(t);
  }, [copied]);
  if (!navigator.clipboard) return null;
  const copy = () => void navigator.clipboard.writeText(text).then(() => setCopied(true), () => {});
  return (
    <>
      <IconButton icon={copied ? "check" : "copy"} label={label} onClick={copy} />
      <span class="f-small f-muted" role="status">
        {copied && "Copied"}
      </span>
    </>
  );
}
