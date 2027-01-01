using System.Security.Cryptography;

namespace H_BetterBot;

/// <summary>Downloads one file. What stands under its real name is always complete and checked.</summary>
public static class H_Download
{
    // a PC that slept or changed its Wi-Fi can keep a dead connection open for ever
    static readonly TimeSpan SilenceLimit = TimeSpan.FromSeconds(60);

    static readonly HttpClient Http = new()
    {
        Timeout = SilenceLimit,
        DefaultRequestHeaders = { { "User-Agent", $"H_BetterBot/{H_Updater.Installed}" } },
    };

    /// <summary>
    /// Downloads [url] to [path], through a .part file beside it. [sha256] is the checksum it must have (null: its publisher
    /// has none); a file already there with that checksum is used as it is. Throws HttpRequestException when the download
    /// stopped, InvalidDataException when the file isn't the one the checksum is for.
    /// </summary>
    public static async Task FileAsync(string url, string path, string? sha256, IProgress<double>? progress = null)
    {
        bool Expected(string hash) => hash.Equals(sha256, StringComparison.OrdinalIgnoreCase);
        if (sha256 != null && File.Exists(path) && Expected(await Task.Run(() => Sha256(path)))) return;

        Directory.CreateDirectory(Path.GetDirectoryName(path)!);
        var part = path + ".part";
        var hash = await ReceiveAsync(url, part, progress);
        if (sha256 != null && !Expected(hash))
        {
            File.Delete(part);
            throw new InvalidDataException($"{Path.GetFileName(path)} doesn't match the release's checksum. Nothing was changed.");
        }
        File.Move(part, path, overwrite: true);
    }

    public static string Sha256(string path)
    {
        using var file = File.OpenRead(path);
        return Convert.ToHexStringLower(SHA256.HashData(file));
    }

    /// <summary>Writes what [url] sends into [file] and returns its checksum.</summary>
    static async Task<string> ReceiveAsync(string url, string file, IProgress<double>? progress)
    {
        using var silence = new CancellationTokenSource(SilenceLimit);
        using var response = await NetworkAsync(() => Http.GetAsync(url, HttpCompletionOption.ResponseHeadersRead, silence.Token));
        response.EnsureSuccessStatusCode();
        var total = response.Content.Headers.ContentLength ?? 0;
        await using var input = await NetworkAsync(() => response.Content.ReadAsStreamAsync(silence.Token));
        await using var output = File.Create(file);
        using var sha = IncrementalHash.CreateHash(HashAlgorithmName.SHA256);
        var buffer = new byte[81920];
        long done = 0;
        while (true)
        {
            silence.CancelAfter(SilenceLimit);
            var n = await NetworkAsync(() => input.ReadAsync(buffer, silence.Token).AsTask());
            if (n == 0) break;
            await output.WriteAsync(buffer.AsMemory(0, n));
            sha.AppendData(buffer, 0, n);
            done += n;
            if (total > 0) progress?.Report((double)done / total);
        }
        return Convert.ToHexStringLower(sha.GetHashAndReset());
    }

    /// <summary>A connection that broke or went silent is a network error, so an IOException from here means this PC's disk.</summary>
    static async Task<T> NetworkAsync<T>(Func<Task<T>> call)
    {
        try { return await call(); }
        catch (Exception e) when (e is IOException or OperationCanceledException)
        {
            throw new HttpRequestException("The download stopped.", e);
        }
    }
}
