import { __library_paramsAtom } from "@/app/(main)/_features/anime-library/_lib/handle-detailed-library-collection"
import { SearchOptions as LibrarySearchOptions } from "@/app/(main)/_features/anime-library/_screens/detailed-library-view"
import { __myListsSearch_paramsInputAtom } from "@/app/(main)/lists/_lib/handle-user-anilist-lists"
import { createStore, Provider } from "jotai"
import { createElement } from "react"
import { renderToString } from "react-dom/server"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { AnilistCollectionLists, SearchOptions as MyListsSearchOptions } from "./anilist-collection-lists"

type SwitchProps = { value: boolean, onValueChange: (value: boolean) => void }

const mocks = vi.hoisted(() => ({ adultSwitch: undefined as SwitchProps | undefined, useLists: vi.fn((..._: unknown[]) => ({})) }))

vi.mock("@/components/ui/switch", () => ({
    Switch: (props: SwitchProps) => {
        mocks.adultSwitch = props
        return null
    },
}))
vi.mock("@/components/ui/select", () => ({ Select: () => null }))
vi.mock("@/components/ui/combobox", () => ({ Combobox: () => null }))
vi.mock("@/app/(main)/_hooks/use-server-status", async importOriginal => ({
    ...await importOriginal<object>(),
    useServerStatus: () => ({ settings: { anilist: { enableAdultContent: true } } }),
}))
vi.mock("@/api/hooks/anilist.hooks", async importOriginal => ({
    ...await importOriginal<object>(),
    useGetAniListStats: () => ({ data: undefined, isLoading: false }),
}))
vi.mock("@/app/(main)/lists/_lib/handle-user-anilist-lists", async importOriginal => ({
    ...await importOriginal<object>(),
    useHandleUserAnilistLists: mocks.useLists,
}))

describe("Adult toggle", () => {
    beforeEach(() => {
        mocks.adultSwitch = undefined
    })

    it.each([
        ["local library", LibrarySearchOptions, __library_paramsAtom],
        ["My Lists", MyListsSearchOptions, __myListsSearch_paramsInputAtom],
    ] as const)("clears the genres and tags of the %s when turned off", (_, SearchOptions, paramsAtom) => {
        const store = createStore()
        store.set(paramsAtom as typeof __library_paramsAtom, draft => {
            draft.isAdult = true
            draft.genre = ["Hentai"]
            draft.tags = ["Nudity"]
        })
        renderToString(createElement(Provider, { store }, createElement(SearchOptions)))

        expect(mocks.adultSwitch?.value).toBe(true)
        mocks.adultSwitch!.onValueChange(false)
        expect(store.get(paramsAtom)).toMatchObject({ isAdult: false, genre: null, tags: null })
    })

    it("applies to the lists on the My Lists page", () => {
        renderToString(createElement(Provider, { store: createStore() }, createElement(AnilistCollectionLists)))
        expect(mocks.useLists).toHaveBeenCalledWith("", undefined, { hasAdultToggle: true })
    })
})
