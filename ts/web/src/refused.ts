import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";

import { RefusalSchema } from "../../gen/f10/v1/caller_pb";

/** refused is the daemon's refusal with its fix, for the stylebook and the tests. */
export const refused = (reason: string, fix: string, code = Code.Unknown) =>
  new ConnectError(`${reason}\nfix: ${fix}`, code, undefined, [{ desc: RefusalSchema, value: create(RefusalSchema, { reason, fix }) }]);
