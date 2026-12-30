export type NativePlayerLifecycleEventType = "open-and-await" | "watch" | "abort-open"

/**
 * Whether a server lifecycle event should be applied to the player state.
 *
 * The backend has no request/correlation id for these events, so a "watch" or "abort-open"
 * that was already in flight when the user closed the player (handleTerminateStream) can still
 * arrive afterward. Applying it would resurrect a stream the user already closed. "open-and-await"
 * always applies - it's the signal that a new stream lifecycle is starting, and re-arms the
 * guard for the events that follow it.
 */
export function shouldApplyNativePlayerEvent(eventType: NativePlayerLifecycleEventType, terminated: boolean): boolean {
    if (eventType === "open-and-await") return true
    return !terminated
}

/**
 * Tracks a request to play the current file again, so that closing the player before the server
 * answers also closes the stream it opens. The server sends "open-and-await" while that stream
 * loads, then "watch", "error" or "abort-open".
 */
export function createReplayGuard() {
    let state: "none" | "requested" | "closed" = "none"
    return {
        request() {
            state = "requested"
        },
        requestFailed() {
            state = "none"
        },
        playerClosed() {
            if (state === "requested") state = "closed"
        },
        // Returns what to do with an event: "stop" ignores it and stops the stream it's about.
        onEvent(eventType: NativePlayerLifecycleEventType | "error"): "apply" | "ignore" | "stop" {
            const closed = state === "closed"
            if (closed && eventType === "open-and-await") return "ignore"
            state = "none"
            if (!closed) return "apply"
            return eventType === "watch" ? "stop" : "ignore"
        },
    }
}
