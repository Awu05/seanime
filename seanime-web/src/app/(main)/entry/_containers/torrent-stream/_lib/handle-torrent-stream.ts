import { HibikeTorrent_AnimeTorrent, HibikeTorrent_BatchEpisodeFiles } from "@/api/generated/types"
import { useTorrentstreamStartStream } from "@/api/hooks/torrentstream.hooks"
import {
    browserCannotPlayMatroska,
    canPlayHls,
    getLearnedUnsupportedVideoCodecs,
    getUnsupportedAudioCodecs,
    getUnsupportedVideoCodecs,
} from "@/app/(main)/_features/video-core/_lib/codec-utils"
import {
    ElectronPlaybackMethod,
    PlaybackTorrentStreaming,
    useCurrentDevicePlaybackSettings,
    useExternalPlayerLink,
} from "@/app/(main)/_atoms/playback.atoms"
import { useAutoPlaySelectedTorrent, useTorrentstreamAutoplay } from "@/app/(main)/_features/autoplay/autoplay"
import { getBatchSelectionParams } from "@/app/(main)/_features/autoplay/batches.ts"
import { usePlaylistManager } from "@/app/(main)/_features/playlists/_containers/global-playlist-manager"
import { useWebsocketMessageListener } from "@/app/(main)/_hooks/handle-websockets"
import { useServerStatus } from "@/app/(main)/_hooks/use-server-status"
import {
    __torrentstream__isLoadedAtom,
    __torrentstream__loadingStateAtom,
    TorrentStreamEvents,
} from "@/app/(main)/entry/_containers/torrent-stream/playback-play-pill"
import {
    __torrentStream_autoSelectFileAtom,
    __torrentStream_currentSessionAutoSelectAtom,
} from "@/app/(main)/entry/_containers/torrent-stream/torrent-stream-page"
import { ForcePlaybackMethod, useForcePlaybackMethod } from "@/app/(main)/entry/_lib/handle-play-media"
import { clientIdAtom } from "@/app/websocket-provider"
import { logger } from "@/lib/helpers/debug"
import { WSEvents } from "@/lib/server/ws-events"
import { __isElectronDesktop__ } from "@/types/constants"
import { useQueryClient } from "@tanstack/react-query"
import Hls from "hls.js"
import { useAtomValue } from "jotai"
import { useSetAtom } from "jotai/react"
import React from "react"

type ManualTorrentStreamSelectionProps = {
    torrent: HibikeTorrent_AnimeTorrent
    mediaId: number
    episodeNumber: number
    aniDBEpisode: string
    chosenFileIndex: number | undefined | null
    batchEpisodeFiles: HibikeTorrent_BatchEpisodeFiles | undefined
    preload?: boolean
}
type AutoSelectTorrentStreamProps = {
    mediaId: number
    episodeNumber: number
    aniDBEpisode: string
    preload?: boolean
}

// Codec compatibility only matters when playback stays in the browser ("nativeplayer") - an
// external player link/app decodes the file itself, so the browser's codec support is irrelevant.
function getRelevantUnsupportedVideoCodecs(playbackType: string): string[] | undefined {
    if (playbackType !== "nativeplayer" || typeof document === "undefined") return undefined
    const video = document.createElement("video")
    const probed = getUnsupportedVideoCodecs(codec => video.canPlayType(codec) as "probably" | "maybe" | "")
    // Auto-select deprioritizes releases whose name says MKV, the same way it does these codecs.
    if (browserCannotPlayMatroska()) probed.push("MKV")
    return [...new Set([...probed, ...getLearnedUnsupportedVideoCodecs()])]
}

// The server converts audio the browser can't decode (e.g. AC3) through HLS, if the browser can play HLS.
function getRelevantAudioSupport(playbackType: string): { unsupportedAudioCodecs: string[], canPlayHls: boolean } | undefined {
    if (playbackType !== "nativeplayer" || typeof document === "undefined") return undefined
    const video = document.createElement("video")
    const canPlayType = (codec: string) => video.canPlayType(codec) as "probably" | "maybe" | ""
    return {
        unsupportedAudioCodecs: getUnsupportedAudioCodecs(canPlayType),
        canPlayHls: canPlayHls({ hlsJsSupported: Hls.isSupported(), canPlayType }),
    }
}

export function useHandleStartTorrentStream() {

    const { mutate, isPending } = useTorrentstreamStartStream()
    const qc = useQueryClient()

    const setLoadingState = useSetAtom(__torrentstream__loadingStateAtom)
    const setIsLoaded = useSetAtom(__torrentstream__isLoadedAtom)
    const { torrentStreamingPlayback, electronPlaybackMethod } = useCurrentDevicePlaybackSettings()
    const { externalPlayerLink } = useExternalPlayerLink()
    const clientId = useAtomValue(clientIdAtom)

    const setCurrentSessionAutoSelect = useSetAtom(__torrentStream_currentSessionAutoSelectAtom)

    const { resetForcePlaybackMethod, getForcePlaybackMethod } = useForcePlaybackMethod()

    const getPlaybackType = React.useCallback((forcePlaybackMethod?: ForcePlaybackMethod) => {
        if (
            (!forcePlaybackMethod && __isElectronDesktop__ && electronPlaybackMethod === ElectronPlaybackMethod.NativePlayer) ||
            (!forcePlaybackMethod && !__isElectronDesktop__ && torrentStreamingPlayback === PlaybackTorrentStreaming.NativePlayer) ||
            (forcePlaybackMethod && forcePlaybackMethod === "nativeplayer")
        ) {
            return "nativeplayer"
        }
        if (!!externalPlayerLink?.length && (
            (!forcePlaybackMethod && torrentStreamingPlayback === PlaybackTorrentStreaming.ExternalPlayerLink) ||
            (forcePlaybackMethod && forcePlaybackMethod === "externalPlayerLink")
        )) {
            return "externalPlayerLink"
        }
        return "default"
    }, [externalPlayerLink, torrentStreamingPlayback, electronPlaybackMethod])

    const handleStreamSelection = (params: ManualTorrentStreamSelectionProps) => {
        const forcePlaybackMethod = getForcePlaybackMethod()
        resetForcePlaybackMethod()
        const playbackType = getPlaybackType(forcePlaybackMethod)
        logger("TORRENT STREAM SELECTION").info("Starting torrent stream", params, playbackType)
        mutate({
            mediaId: params.mediaId,
            episodeNumber: params.episodeNumber,
            torrent: params.torrent,
            aniDBEpisode: params.aniDBEpisode,
            autoSelect: false,
            fileIndex: params.chosenFileIndex ?? undefined,
            playbackType,
            clientId: clientId || "",
            batchEpisodeFiles: params.batchEpisodeFiles,
            preload: params.preload,
            unsupportedVideoCodecs: getRelevantUnsupportedVideoCodecs(playbackType),
            ...getRelevantAudioSupport(playbackType),
        }, {
            onSuccess: () => {
                // setLoadingState(null)
            },
            onError: () => {
                setLoadingState(null)
                setIsLoaded(false)
            },
        })
    }

    const handleAutoSelectStream = (params: AutoSelectTorrentStreamProps) => {
        const forcePlaybackMethod = getForcePlaybackMethod()
        resetForcePlaybackMethod()
        const playbackType = getPlaybackType(forcePlaybackMethod)
        logger("TORRENT STREAM SELECTION").info("Starting torrent stream (auto select)", params, playbackType)
        mutate({
            mediaId: params.mediaId,
            episodeNumber: params.episodeNumber,
            aniDBEpisode: params.aniDBEpisode,
            autoSelect: true,
            torrent: undefined,
            playbackType,
            clientId: clientId || "",
            preload: params.preload,
            unsupportedVideoCodecs: getRelevantUnsupportedVideoCodecs(playbackType),
            ...getRelevantAudioSupport(playbackType),
        }, {
            onError: () => {
                setLoadingState(null)
                setIsLoaded(false)
                React.startTransition(() => {
                    setCurrentSessionAutoSelect(false)
                })
            },
        })
    }

    return {
        isUsingNativePlayer: (__isElectronDesktop__ && electronPlaybackMethod === ElectronPlaybackMethod.NativePlayer) ||
            (!__isElectronDesktop__ && torrentStreamingPlayback === PlaybackTorrentStreaming.NativePlayer),
        handleStreamSelection,
        handleAutoSelectStream,
        isPending,
    }
}

export function useTorrentStreamListener() {
    const serverStatus = useServerStatus()
    const { currentPlaylist, nextPlaylistEpisode } = usePlaylistManager()
    const { torrentstreamAutoplayInfo, autoplayNextTorrentstreamEpisode } = useTorrentstreamAutoplay()
    const { autoPlayTorrent } = useAutoPlaySelectedTorrent()
    const { handleStreamSelection, handleAutoSelectStream } = useHandleStartTorrentStream()
    const torrentStream_autoSelectFile = useAtomValue(__torrentStream_autoSelectFileAtom)

    const torrentStream_currentSessionAutoSelect = serverStatus?.torrentstreamSettings?.autoSelect

    useWebsocketMessageListener({
        type: WSEvents.TORRENTSTREAM_STATE,
        onMessage: ({ state }: { state: TorrentStreamEvents }) => {
            switch (state) {
                case TorrentStreamEvents.PreloadNextStream:
                    if (currentPlaylist && nextPlaylistEpisode) {
                        const episode = nextPlaylistEpisode.episode
                        if (!episode) return
                        if (torrentStream_currentSessionAutoSelect) {
                            logger("TORRENT STREAM LISTENER").info("Auto select is enabled, preparing next stream with auto select")
                            handleAutoSelectStream({
                                mediaId: episode.baseAnime?.id!,
                                episodeNumber: episode.episodeNumber!,
                                aniDBEpisode: episode.aniDBEpisode!,
                                preload: true,
                            })
                            return
                        } else if (
                            autoPlayTorrent?.torrent?.isBatch &&
                            torrentStream_autoSelectFile &&
                            autoPlayTorrent.entry.mediaId === episode.baseAnime?.id
                        ) {
                            logger("TORRENT STREAM LISTENER")
                                .info("Previous selection matches, preparing next stream by auto-selecting file for torrent stream")
                            const batchParams = getBatchSelectionParams(autoPlayTorrent.batchFiles, episode.episodeNumber!, episode.aniDBEpisode!)
                            handleStreamSelection({
                                mediaId: episode.baseAnime?.id!,
                                episodeNumber: episode.episodeNumber!,
                                aniDBEpisode: episode.aniDBEpisode!,
                                torrent: autoPlayTorrent.torrent,
                                chosenFileIndex: batchParams.fileIndex,
                                batchEpisodeFiles: batchParams.batchEpisodeFiles,
                                preload: true,
                            })
                            return
                        }
                    } else if (torrentstreamAutoplayInfo) {
                        logger("TORRENT STREAM LISTENER").info("Preparing next stream for episode", torrentstreamAutoplayInfo)
                        autoplayNextTorrentstreamEpisode(true)
                    }
                    break
            }
        },
    })
}
