export type AutoplayVideoTarget = {
    muted: boolean
    play: () => Promise<void>
}

/**
 * Idempotently attempts to start playback (guarded by triggeredRef so multiple signals - e.g.
 * HLS.js's FRAG_BUFFERED plus the browser's own `canplay` event - can race to call this without
 * double-triggering). If the browser blocks an unmuted autoplay, mutes the video, calls
 * onMuted and retries, since browsers generally allow muted autoplay even when they block audible autoplay. Some browsers (e.g.
 * Android WebView-based TV browsers) block unmuted autoplay unconditionally, since they never
 * accumulate the per-site engagement history desktop browsers use to grant an exception.
 */
export function attemptAutoplay(
    videoElement: AutoplayVideoTarget,
    triggeredRef: { current: boolean },
    onError?: (message: string, err: unknown) => void,
    onMuted?: () => void,
): void {
    if (triggeredRef.current) return
    triggeredRef.current = true

    videoElement.play().catch(err => {
        onError?.("Failed to autoplay, retrying", err)
        if (err instanceof DOMException && err.name === "NotAllowedError") {
            videoElement.muted = true
            onMuted?.()
        }
        videoElement.play().catch(retryErr => {
            onError?.("Failed to autoplay on retry", retryErr)
        })
    })
}

/**
 * Calls back on the first click or key press that lets the page play sound.
 * Runs after the event's own handlers, so a mute button still sees the state the user acted on.
 * Returns a cleanup function.
 */
export function onFirstUserGesture(callback: () => void, target: EventTarget = window): () => void {
    let timeout: ReturnType<typeof setTimeout> | undefined

    const handler = (e: Event) => {
        // Enter and Space on a button are followed by a click, which is handled instead
        const key = (e as KeyboardEvent).key
        if (e.type === "keydown" && (key === "Enter" || key === " ") && (e.target as Element | null)?.closest?.("button")) return
        // Some keys, such as Escape, don't count. Unmuting then would make the browser pause the video.
        if (navigator.userActivation?.isActive === false) return
        cleanup()
        timeout = setTimeout(callback)
    }

    const cleanup = () => {
        clearTimeout(timeout)
        target.removeEventListener("click", handler, { capture: true })
        target.removeEventListener("keydown", handler, { capture: true })
    }

    target.addEventListener("click", handler, { capture: true })
    target.addEventListener("keydown", handler, { capture: true })
    return cleanup
}
