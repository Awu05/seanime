import { useDirectstreamPlayLocalFile } from "@/api/hooks/directstream.hooks"
import { getBrowserAudioSupport, getBrowserUnsupportedVideoCodecs } from "@/app/(main)/_features/video-core/_lib/browser-support"
import { useServerStatus } from "@/app/(main)/_hooks/use-server-status"
import { useMediastreamActiveOnDevice } from "@/app/(main)/mediastream/_lib/mediastream.atoms"
import { clientIdAtom } from "@/app/websocket-provider"
import { useAtomValue } from "jotai"

// usePlayLocalFileInBrowser plays local files in the built-in player, converted by the server if the browser
// can't play them.
export function usePlayLocalFileInBrowser() {
    const settings = useServerStatus()?.mediastreamSettings
    const clientId = useAtomValue(clientIdAtom)
    const { activeOnDevice } = useMediastreamActiveOnDevice()
    const { mutate } = useDirectstreamPlayLocalFile()

    const canStreamInBrowser = !!settings?.transcodeEnabled && !!activeOnDevice

    function playLocalFileInBrowser(path: string, options?: { failedToPlay?: boolean, onError?: () => void }) {
        const { unsupportedAudioCodecs, canPlayHls } = getBrowserAudioSupport()
        mutate({
            path,
            clientId: clientId ?? "",
            unsupportedCodecs: [...getBrowserUnsupportedVideoCodecs(), ...unsupportedAudioCodecs],
            canPlayHls,
            failedToPlay: options?.failedToPlay,
        }, { onError: options?.onError })
    }

    return {
        canStreamInBrowser,
        canConvert: canStreamInBrowser && !settings?.directPlayOnly,
        playLocalFileInBrowser,
    }
}
