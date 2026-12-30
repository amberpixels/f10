import { useEffect, useState } from "preact/hooks";

import type { GetRecordResponse, RecordKind } from "../../../gen/f10/v1/records_pb";
import { message, notFound } from "../api";
import { api } from "../store";

export type RecordRead = { got: GetRecordResponse | null; error: string; gone: boolean };

/** useRecord reads one record, once: it never changes under its name, but for the tasks an audit's findings became. */
export function useRecord(project: string, kind: RecordKind, name: string): RecordRead {
  const [read, setRead] = useState<RecordRead>({ got: null, error: "", gone: false });
  useEffect(() => {
    let left = false;
    api.records
      .getRecord({ project, kind, name })
      .then((got) => !left && setRead({ got, error: "", gone: false }))
      .catch((e) => !left && setRead({ got: null, error: message(e), gone: notFound(e) }));
    return () => {
      left = true;
    };
  }, []);
  return read;
}
