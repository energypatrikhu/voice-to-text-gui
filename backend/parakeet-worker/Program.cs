using System.Diagnostics;
using System.Text.Json;
using Parakeet;

static void Emit(object value)
{
    Console.Out.WriteLine(JsonSerializer.Serialize(value));
    Console.Out.Flush();
}

if (args.Length != 1)
{
    Emit(new { type = "error", message = "Expected the Parakeet model cache path." });
    return 2;
}

var modelPath = Path.GetFullPath(args[0]);
try
{
    Directory.CreateDirectory(Path.GetDirectoryName(modelPath)!);
    Emit(new { type = "status", message = "Preparing the offline multilingual Parakeet model." });
    var options = new ParakeetOptions
    {
        Threads = Math.Max(1, Environment.ProcessorCount - 1),
        ChunkSeconds = 300,
        ChunkOverlapSeconds = 15
    };
    using var asr = await ParakeetAsr.LoadAsync(
        ParakeetModel.TdtV3,
        options,
        downloadToPath: modelPath,
        reportProgress: progress => Emit(new
        {
            type = "download",
            downloadedBytes = progress.DownloadedBytes,
            totalBytes = progress.TotalBytes,
            fraction = progress.Fraction,
            fileName = progress.FileName
        }));

    Emit(new { type = "ready", precision = asr.Precision.ToString(), threads = options.Threads });
    string? line;
    while ((line = Console.ReadLine()) is not null)
    {
        try
        {
            using var request = JsonDocument.Parse(line);
            var id = request.RootElement.GetProperty("id").GetInt64();
            var wavPath = request.RootElement.GetProperty("wavPath").GetString();
            if (string.IsNullOrWhiteSpace(wavPath))
                throw new InvalidDataException("A WAV path is required.");
            var timer = Stopwatch.StartNew();
            var result = asr.TranscribeFile(wavPath);
            timer.Stop();
            Emit(new
            {
                type = "result",
                id,
                text = result.Text,
                elapsedMs = timer.ElapsedMilliseconds,
                featureMs = result.FeatureTime.TotalMilliseconds,
                encoderMs = result.EncoderTime.TotalMilliseconds,
                decoderMs = result.DecoderTime.TotalMilliseconds,
                audioSeconds = result.AudioSeconds,
                realTimeFactor = result.RealTimeFactor,
                precision = asr.Precision.ToString()
            });
        }
        catch (Exception ex)
        {
            Emit(new { type = "requestError", message = ex.Message });
        }
    }
    return 0;
}
catch (Exception ex)
{
    Emit(new { type = "error", message = ex.ToString() });
    return 1;
}
