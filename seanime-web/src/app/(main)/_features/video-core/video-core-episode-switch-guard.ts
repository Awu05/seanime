/**
 * Allows one episode switch per loaded stream.
 *
 * A held or chattering media key (or headset/remote) can fire "previous track" many times before
 * the requested episode replaces the current one. Each extra request would start another stream on
 * the server, which tears down the one just requested and leaves the player stuck loading.
 *
 * Requests made from the same stream are ignored until a new stream loads (its key differs) or
 * `expiryMs` passes, so a switch that never happened (picker closed, request failed) can be retried.
 */
export class EpisodeSwitchGuard {
    private streamKey: string | null = null
    private startedAt = 0

    constructor(private readonly expiryMs: number, private readonly now: () => number = Date.now) {}

    tryBegin(streamKey: string): boolean {
        const t = this.now()
        if (this.streamKey === streamKey && t - this.startedAt < this.expiryMs) return false
        this.streamKey = streamKey
        this.startedAt = t
        return true
    }
}
