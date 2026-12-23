export type ConnectionStateName = 'not-connected' | 'connected' | 'refused' | 'unreachable' | 'too-old' | 'environment';

export interface ConnectionState {
  state: ConnectionStateName;
  host: string;
  /** Fills the form; with fixedAddress the environment sets it. */
  address: string;
  fixedAddress: boolean;
  /** What this computer is called on Hosting unless the author changes it. */
  name: string;
}

export type ConnectFailure =
  | 'invalid-code'
  | 'bad-address'
  | 'too-old'
  | 'not-hosting'
  | 'unreachable'
  | 'redirected'
  | 'bad-answer'
  | 'publishing'
  | 'switching'
  | 'environment'
  | 'loopback-only'
  | 'not-saved'
  | 'failed';

export class PairingError extends Error {
  code: ConnectFailure;
  constructor(code: ConnectFailure) {
    super(code);
    this.code = code;
  }
}

async function send(init?: RequestInit): Promise<Response> {
  let res: Response;
  try {
    res = await fetch('/api/studio/pairing', init);
  } catch {
    throw new PairingError('failed');
  }
  if (!res.ok) {
    const body = (await res.json().catch(() => ({}))) as { code?: ConnectFailure };
    throw new PairingError(body.code ?? 'failed');
  }
  return res;
}

export const pairingApi = {
  state: async () => (await send()).json() as Promise<ConnectionState>,
  connect: async (input: { address: string; code: string; name: string }) => {
    await send({ method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(input) });
  },
  disconnect: async () => (await send({ method: 'DELETE' })).json() as Promise<{ revoked: boolean }>,
};
