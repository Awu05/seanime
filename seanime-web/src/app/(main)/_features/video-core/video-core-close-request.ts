import React from "react"

// Sent by the Android TV app (assets/tv-navigation.js) when Back is pressed twice. Preventing its default
// tells the app that a player was open.
export const CLOSE_PLAYER_EVENT = "seanime:close-player"

export function useCloseRequest(enabled: boolean, onClose: () => void) {
    const onCloseRef = React.useRef(onClose)
    onCloseRef.current = onClose

    React.useEffect(() => {
        if (!enabled) return

        function handleRequest(e: Event) {
            e.preventDefault()
            onCloseRef.current()
        }

        window.addEventListener(CLOSE_PLAYER_EVENT, handleRequest)
        return () => window.removeEventListener(CLOSE_PLAYER_EVENT, handleRequest)
    }, [enabled])
}
