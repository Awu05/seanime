import type { AL_AnimeDetailsById_Media, AL_MangaDetailsById_Media, Anime_Entry, Manga_Entry } from "@/api/generated/types"
import { RelationsRecommendationsSection } from "@/app/(main)/entry/_components/relations-recommendations-section"
import { MangaRecommendations } from "@/app/(main)/manga/_components/manga-recommendations"
import { createElement, ReactElement } from "react"
import { renderToString } from "react-dom/server"
import { beforeEach, describe, expect, it, vi } from "vitest"

type CardProps = { media: { id: number }, type: string, onNavigate?: () => void }

const cards = vi.hoisted(() => [] as CardProps[])

vi.mock("@/app/(main)/_features/media/_components/media-entry-card", () => ({
    MediaEntryCard: (props: CardProps) => {
        cards.push(props)
        return null
    },
}))
vi.mock("@/app/(main)/_features/media/_components/media-card-grid", () => ({
    MediaCardGrid: ({ children }: { children: ReactElement }) => children,
}))
vi.mock("@/app/(main)/_features/media/_components/media-entry-page-loading-display", () => ({ MediaEntryDetailsSkeleton: () => null }))
vi.mock("@/app/(main)/_hooks/use-server-status", () => ({
    useServerStatus: () => ({ settings: { library: { enableManga: true } } }),
}))

const recommendations = { edges: [{ node: { mediaRecommendation: { id: 30 } } }] }

const animeDetails = {
    relations: {
        edges: [
            { relationType: "SOURCE", node: { id: 10, format: "MANGA" } },
            { relationType: "SEQUEL", node: { id: 20, format: "TV" } },
        ],
    },
    recommendations,
} as AL_AnimeDetailsById_Media

const mangaDetails = {
    relations: { edges: [{ relationType: "ADAPTATION", node: { id: 20, type: "ANIME", format: "TV" } }] },
    recommendations,
} as AL_MangaDetailsById_Media

function clicksFor(render: (onMediaClick?: (id: number, type: string) => void) => ReactElement) {
    const clicks: unknown[][] = []
    renderToString(render((...args) => clicks.push(args)))
    cards.forEach(card => card.onNavigate?.())
    return clicks
}

describe("related titles", () => {
    beforeEach(() => {
        cards.length = 0
    })

    it("reports clicks on an anime's relations and recommendations", () => {
        expect(clicksFor(onMediaClick => createElement(RelationsRecommendationsSection, {
            entry: {} as Anime_Entry, details: animeDetails, onMediaClick,
        }))).toEqual([[10, "manga"], [20, "anime"], [30, "anime"]])
    })

    it("reports clicks on a manga's relations and recommendations", () => {
        expect(clicksFor(onMediaClick => createElement(MangaRecommendations, {
            entry: {} as Manga_Entry, details: mangaDetails, onMediaClick,
        }))).toEqual([[20, "anime"], [30, "manga"]])
    })

    it("keeps the cards as page links without a click handler", () => {
        renderToString(createElement(RelationsRecommendationsSection, { entry: {} as Anime_Entry, details: animeDetails }))
        renderToString(createElement(MangaRecommendations, { entry: {} as Manga_Entry, details: mangaDetails }))
        expect(cards).toHaveLength(5)
        expect(cards.every(card => card.onNavigate === undefined)).toBe(true)
    })
})
