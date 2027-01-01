import { API_ENDPOINTS } from "@/api/generated/endpoints"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { createElement } from "react"
import { renderToString } from "react-dom/server"
import { expect, it, vi } from "vitest"
import { useDeleteLocalFiles } from "./localfiles.hooks"

const requests = vi.hoisted(() => ({ send: vi.fn() }))

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock("@/api/client/requests", async () => {
    const { useMutation } = await import("@tanstack/react-query")
    return {
        useServerMutation: (options: object) => useMutation({ mutationFn: requests.send, ...options }),
        useServerQuery: vi.fn(),
    }
})

it.each([
    ["succeeds", () => Promise.resolve(true)],
    ["fails after deleting some files", () => Promise.reject(new Error("could not delete 1 of 2 files"))],
])("refreshes the file lists when the request %s", async (_, response) => {
    requests.send.mockImplementation(response)
    const client = new QueryClient()
    const keys = [
        API_ENDPOINTS.ANIME_COLLECTION.GetLibraryCollection.key,
        API_ENDPOINTS.ANIME_ENTRIES.GetAnimeEntry.key,
        API_ENDPOINTS.LIBRARY_EXPLORER.GetLibraryExplorerFileTree.key,
    ]
    keys.forEach(key => client.setQueryData([key], {}))

    let deleteFiles!: ReturnType<typeof useDeleteLocalFiles>["mutateAsync"]
    const Harness = () => {
        deleteFiles = useDeleteLocalFiles().mutateAsync
        return null
    }
    renderToString(createElement(QueryClientProvider, { client }, createElement(Harness)))
    await deleteFiles({ paths: ["/library/01.mkv", "/library/02.mkv"] }).catch(() => undefined)

    keys.forEach(key => expect(client.getQueryState([key])?.isInvalidated).toBe(true))
})
