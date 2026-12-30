import { useAction } from "../action";
import { P } from "../api";
import { Button } from "../kit/Button";
import { Notice } from "../kit/Notice";
import { caller, can } from "../session";
import { api } from "../store";

/** StopKey ends a running explain or answer. done reads how it ended. */
export function StopKey({ project, run, done }: { project: string; run: string; done: () => Promise<void> }) {
  const { busy, error, run: act } = useAction();
  if (!can(caller.value, P.stopExplain)) return null;
  const stop = async () => {
    await api.explains.stopExplain({ project, run });
    await done();
    return "";
  };
  return (
    <>
      <Button busy={busy} busyLabel="Stopping" onClick={() => void act(stop)}>
        Stop
      </Button>
      {error && <Notice tone="bad">{error.reason}</Notice>}
    </>
  );
}
