---
title: Storage in Swift
description: Upload multipart files from memory or disk, validate downloads with ETags, and manage files with the Nhost Swift SDK.
sidebar:
  label: Storage
---

Use `nhost.storage` on the [Nhost client](./main#quick-start). These examples assume your role can upload, read, and delete files in the `default` bucket.

## Upload and download bytes

Pass `NhostUploadFile.data` for bytes already in memory. `uploadFiles` sends a multipart request and returns `StorageFileMetadata` for each processed file. Save the file ID for future requests.

```swift
let bytes = Data("Hello from Swift".utf8)
let upload = try await nhost.storage.uploadFiles(
    bucketId: "default",
    files: [
        .data(bytes, name: "hello.txt", metadata: ["source": .string("swift")],
              contentType: "text/plain")
    ]
)

if let file = upload.body.processedFiles.first {
    let download = try await nhost.storage.getFile(id: file.id)
    print("Bytes match:", download.body == bytes)
}
```

The generated `uploadFiles(body:)` overload accepts `StorageUploadFilesBody(bucketId:metadata:file:)`. Pass an array of `Data` in `file`. When you supply `metadata`, each `StorageUploadFileMetadata` entry describes the file at the same index.

## Stream an upload from disk

For a large local file, pass a readable file URL as `movieURL`. The file name defaults to the URL's last path component.

```swift
let movie = try await nhost.storage.uploadFiles(
    bucketId: "default",
    files: [.fileURL(movieURL, contentType: "video/mp4")]
)
print(movie.body.processedFiles.count)
```

If any source uses `.fileURL`, the SDK builds a temporary multipart file, streams it with `URLSessionTransport`, and removes it after the request. Allow space for that temporary file. The SDK buffers downloads and uploads made entirely from `.data` sources in memory. Apple's [bounded transport](./fetch#limit-response-sizes-on-apple-platforms) accepts in-memory uploads but rejects file-backed bodies.

## Reuse a download with If-None-Match

Store the download and its `ETag` together. Send the original ETag, including any quotes, when you request the same file and transformation again. The generated client treats every non-2xx response as an HTTP error, **including `304 Not Modified`**. Reuse your saved bytes in that case, not the empty response body.

```swift
func revalidate(
    storage: StorageClient, id: String, previous: NhostResponse<Data>
) async throws -> NhostResponse<Data> {
    guard let etag = previous.header(named: "ETag") else {
        return try await storage.getFile(id: id)
    }
    do {
        return try await storage.getFile(
            id: id, headers: StorageGetFileHeaders(ifNoneMatch: etag)
        )
    } catch let FetchError.http(error) where error.origin == .request && error.status == 304 {
        return previous
    }
}
```

Keep saved bytes separate for each account and file variant. This HTTP check is independent of the [GraphQL cache](./graphql-cache). For headers without downloading the content, use `getFileMetadataHeaders(id:)`. For a byte range, pass `StorageGetFileHeaders(range: "bytes=0-1023")` to `getFile`.

## Transform, replace, and delete files

For an image, pass a `StorageGetFileQuery`. The options are blur (`b`), output format (`f`), height (`h`), quality (`q`), and width (`w`). For example, request a 320-pixel-wide WebP variant of an existing image:

```swift
let thumbnail = try await nhost.storage.getFile(
    id: imageID, query: StorageGetFileQuery(f: .webp, w: 320)
)
print(thumbnail.body.count)
```

Use `replaceFile` with `StorageReplaceFileBody` to change content or metadata. Use `getFilePresignedURL(id:)` for a temporary download URL. Its body contains `url` and `expiration` in seconds. Treat the URL as a credential.

Delete the example upload when you're done:

```swift
if let file = upload.body.processedFiles.first {
    _ = try await nhost.storage.deleteFile(id: file.id)
}
```

## Handle Storage errors

For `FetchError.http(let error)`, use `error.decodedBody(StorageErrorResponse.self)`. A multipart upload can fail after processing some files. Check `error.decodedBody(StorageErrorResponseWithProcessedFiles.self)?.processedFiles` before retrying so you don't upload the same files twice. See [shared errors](./fetch#handle-errors) for other failures.

## StorageClient methods

See the [`StorageClient` reference](./api/storage#storageclient) for the methods the SDK generates from the [Storage API](/reference/storage) and both [`uploadFiles` overloads](./api/storage#uploadfiles). HTTP methods are `async throws`, accept optional `extraHeaders: [String: String]`, and return `NhostResponse<T>`. When `T` is `Void`, read the status and headers instead of the body.

Run maintenance operations only from a trusted environment. Use `listBrokenMetadata()` and `listOrphanedFiles()` to review affected records before running `deleteBrokenMetadata()` or `deleteOrphanedFiles()`. `listFilesNotUploaded()` identifies incomplete uploads.
