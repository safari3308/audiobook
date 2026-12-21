/** What the Book workspace gives the page in its centre column. */
export interface WorkspaceContext {
  /** Reloads the Book (its Chapter list) and the narration state after the page changed something. */
  reload: () => void;
}
