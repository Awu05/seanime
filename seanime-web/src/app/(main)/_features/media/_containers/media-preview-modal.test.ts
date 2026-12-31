import { canGoBackInMediaPreviewAtom, currentMediaPreviewAtom, openMediaPreviewAtom } from "@/app/(main)/_features/media/_lib/media-preview.atoms"
import { createStore, Provider } from "jotai"
import { createElement, ReactNode } from "react"
import { renderToString } from "react-dom/server"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { MediaPreviewModal } from "./media-preview-modal"

type ModalProps = { open: boolean, onOpenChange: (open: boolean) => void, onEscapeKeyDown: (e: { preventDefault: () => void }) => void, children: ReactNode }
type SectionProps = { onMediaClick: (mediaId: number, type: "anime" | "manga") => void }

const rendered = vi.hoisted(() => ({} as { modal: ModalProps, anime?: SectionProps, manga?: SectionProps }))

vi.mock("@/components/ui/modal", () => ({
    Modal: (props: ModalProps) => {
        rendered.modal = props
        return props.children
    },
}))
vi.mock("@/app/(main)/entry/_components/relations-recommendations-section", () => ({
    RelationsRecommendationsSection: (props: SectionProps) => {
        rendered.anime = props
        return null
    },
}))
vi.mock("@/app/(main)/manga/_components/manga-recommendations", () => ({
    MangaRecommendations: (props: SectionProps) => {
        rendered.manga = props
        return null
    },
}))
vi.mock("@/api/hooks/anilist.hooks", () => ({ useGetAnilistAnimeDetails: () => ({ data: {}, isLoading: false }) }))
vi.mock("@/api/hooks/anime_entries.hooks", () => ({ useGetAnimeEntry: () => ({ data: { media: {} }, isLoading: false }) }))
vi.mock("@/api/hooks/manga.hooks", () => ({
    useGetMangaEntry: () => ({ data: { media: {} }, isLoading: false }),
    useGetMangaEntryDetails: () => ({ data: {}, isLoading: false }),
}))
vi.mock("@/app/(main)/_features/media/_components/media-page-header-components", () => ({ MediaPageHeaderEntryDetails: () => null }))
vi.mock("@/app/(main)/_features/anime/_components/trailer-modal", () => ({ TrailerModal: () => null }))
vi.mock("@/app/(main)/entry/_containers/episode-list/episode-section", () => ({ EpisodeSection: () => null }))
vi.mock("@/app/(main)/entry/_containers/torrent-search/torrent-search-button", () => ({ TorrentSearchButton: () => null }))
vi.mock("@/app/(main)/entry/_containers/torrent-search/torrent-search-drawer", async () => {
    const { atom } = await import("jotai")
    return { __torrentSearch_selectionAtom: atom(), __torrentSearch_selectionEpisodeAtom: atom(), TorrentSearchDrawer: () => null }
})
vi.mock("@/app/(main)/entry/_containers/torrent-search/torrent-search-container", async () => {
    const { atom } = await import("jotai")
    return { __torrentSearch_selectedTorrentsAtom: atom([]) }
})
vi.mock("@/components/shared/sea-link", () => ({ SeaLink: () => null }))
vi.mock("@/lib/navigation", () => ({ usePathname: () => "/schedule" }))

describe("MediaPreviewModal", () => {
    let store = createStore()
    const render = () => {
        delete rendered.anime
        delete rendered.manga
        return renderToString(createElement(Provider, { store }, createElement(MediaPreviewModal)))
    }
    const escape = () => {
        const preventDefault = vi.fn()
        rendered.modal.onEscapeKeyDown({ preventDefault })
        return preventDefault
    }

    beforeEach(() => {
        store = createStore()
        store.set(openMediaPreviewAtom, { mediaId: 1, type: "anime" })
    })

    it("opens related titles in the popup and goes back with Escape", () => {
        expect(render()).not.toContain("aria-label=\"Back\"")

        rendered.anime!.onMediaClick(2, "manga")
        expect(render()).toContain("aria-label=\"Back\"")
        rendered.manga!.onMediaClick(3, "anime")
        render()
        expect(store.get(currentMediaPreviewAtom)).toEqual({ mediaId: 3, type: "anime" })

        expect(escape()).toHaveBeenCalledOnce()
        expect(store.get(currentMediaPreviewAtom)).toEqual({ mediaId: 2, type: "manga" })
        render()
        escape()
        expect(store.get(currentMediaPreviewAtom)).toEqual({ mediaId: 1, type: "anime" })
    })

    it("lets Escape close the popup on the first title", () => {
        render()
        expect(escape()).not.toHaveBeenCalled()
        rendered.modal.onOpenChange(false)
        render()
        expect(rendered.modal.open).toBe(false)
    })

    it("closes from any title when dismissed", () => {
        store.set(openMediaPreviewAtom, { mediaId: 2, type: "anime" })
        render()
        rendered.modal.onOpenChange(false)
        expect(store.get(currentMediaPreviewAtom)).toBeUndefined()
        expect(store.get(canGoBackInMediaPreviewAtom)).toBe(false)
    })
})
