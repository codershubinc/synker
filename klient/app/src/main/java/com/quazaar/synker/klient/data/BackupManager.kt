package com.quazaar.synker.klient.data

import android.content.ContentValues
import android.content.Context
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import android.util.Log
import com.quazaar.synker.klient.sync.QuazaarSyncManager
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.io.File
import java.io.FileOutputStream
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

object BackupManager {
    private const val TAG = "BackupManager"
    private const val PREF_LAST_AUTO_BACKUP = "last_auto_backup_date"
    private const val MAX_AUTO_BACKUPS = 7
    private val autoBackupMutex = Mutex()

    /**
     * Saves JSON backup string to the device's public Downloads directory.
     * Uses MediaStore on Android 10+ (API 29+), and direct file write on older versions,
     * with fallback to app external files dir.
     *
     * @return Result with saved path or descriptive location.
     */
    suspend fun saveBackupToDownloads(context: Context, jsonContent: String): Result<String> = withContext(Dispatchers.IO) {
        val timeStamp = SimpleDateFormat("yyyyMMdd_HHmmss", Locale.getDefault()).format(Date())
        val fileName = "quazaar_data_backup_$timeStamp.json"

        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                val contentValues = ContentValues().apply {
                    put(MediaStore.MediaColumns.DISPLAY_NAME, fileName)
                    put(MediaStore.MediaColumns.MIME_TYPE, "application/json")
                    put(MediaStore.MediaColumns.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS)
                }

                val resolver = context.contentResolver
                val uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, contentValues)
                    ?: return@withContext Result.failure(Exception("Failed to create MediaStore entry in Downloads"))

                resolver.openOutputStream(uri)?.use { outStream ->
                    outStream.write(jsonContent.toByteArray(Charsets.UTF_8))
                    outStream.flush()
                } ?: return@withContext Result.failure(Exception("Failed to open output stream to Downloads"))

                return@withContext Result.success("Downloads/$fileName")
            } else {
                // API 26-28 legacy path
                val downloadsDir = Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS)
                if (!downloadsDir.exists()) {
                    downloadsDir.mkdirs()
                }
                val file = File(downloadsDir, fileName)
                FileOutputStream(file).use { outStream ->
                    outStream.write(jsonContent.toByteArray(Charsets.UTF_8))
                    outStream.flush()
                }
                return@withContext Result.success(file.absolutePath)
            }
        } catch (e: Exception) {
            // Fallback to app external files dir if public downloads write failed
            try {
                val fallbackDir = context.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS)
                val fallbackFile = File(fallbackDir, fileName)
                fallbackFile.writeText(jsonContent)
                return@withContext Result.success(fallbackFile.absolutePath)
            } catch (fallbackEx: Exception) {
                return@withContext Result.failure(e)
            }
        }
    }

    /**
     * Reads JSON content from a Uri (picked by user via SAF OpenDocument).
     */
    suspend fun readBackupFromUri(context: Context, uri: Uri): Result<String> = withContext(Dispatchers.IO) {
        try {
            val content = context.contentResolver.openInputStream(uri)?.use { stream ->
                stream.bufferedReader(Charsets.UTF_8).readText()
            } ?: return@withContext Result.failure(Exception("Unable to read selected file"))
            Result.success(content)
        } catch (e: Exception) {
            Result.failure(e)
        }
    }

    /**
     * Finds latest backup file in public or app Downloads directory if accessible.
     */
    suspend fun findLatestBackupFile(context: Context): File? = withContext(Dispatchers.IO) {
        try {
            val candidates = mutableListOf<File>()

            val publicDownloads = Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS)
            if (publicDownloads.exists() && publicDownloads.canRead()) {
                val files = publicDownloads.listFiles { f ->
                    f.isFile && (f.name.startsWith("quazaar_data_") || f.name.startsWith("quazaar_backup_")) && f.name.endsWith(".json")
                }
                if (files != null) candidates.addAll(files)
            }

            val appDownloads = context.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS)
            if (appDownloads != null && appDownloads.exists()) {
                val files = appDownloads.listFiles { f ->
                    f.isFile && (f.name.startsWith("quazaar_data_") || f.name.startsWith("quazaar_backup_")) && f.name.endsWith(".json")
                }
                if (files != null) candidates.addAll(files)
            }

            candidates.maxByOrNull { it.lastModified() }
        } catch (_: Exception) {
            null
        }
    }

    /**
     * Automatically creates a daily JSON backup in app Downloads if today's backup hasn't run yet,
     * keeping the most recent 7 daily auto-backups.
     */
    suspend fun runDailyAutoBackupIfNeeded(
        context: Context,
        dbHelper: MusicDatabaseHelper,
        syncManager: QuazaarSyncManager
    ) = withContext(Dispatchers.IO) {
        autoBackupMutex.withLock {
            try {
                val todayStr = SimpleDateFormat("yyyy-MM-dd", Locale.getDefault()).format(Date())
                val prefs = context.getSharedPreferences("synker_prefs", Context.MODE_PRIVATE)
                if (prefs.getString(PREF_LAST_AUTO_BACKUP, "") == todayStr) {
                    return@withLock
                }

                if (dbHelper.getUniqueTracksCount() == 0 && dbHelper.totalListenSeconds.value <= 0L) {
                    return@withLock
                }

                val dir = context.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS) ?: return@withLock
                if (!dir.exists()) dir.mkdirs()

                val targetFile = File(dir, "quazaar_data_auto_$todayStr.json")
                if (!targetFile.exists()) {
                    val jsonString = syncManager.buildSyncPayload(dbHelper, forceOverride = true)
                    val formattedJson = JSONObject(jsonString).toString(4)
                    val tmpFile = File(dir, "quazaar_data_auto_$todayStr.json.tmp")
                    tmpFile.writeText(formattedJson, Charsets.UTF_8)
                    if (!tmpFile.renameTo(targetFile)) {
                        targetFile.writeText(formattedJson, Charsets.UTF_8)
                        tmpFile.delete()
                    }
                    pruneOldAutoBackups(dir)
                    Log.i(TAG, "Created daily auto-backup: ${targetFile.absolutePath}")
                }

                prefs.edit().putString(PREF_LAST_AUTO_BACKUP, todayStr).apply()
            } catch (e: Exception) {
                Log.w(TAG, "Daily auto-backup failed: ${e.message}")
            }
        }
    }

    private fun pruneOldAutoBackups(dir: File) {
        val autoFiles = dir.listFiles { f ->
            f.isFile && f.name.startsWith("quazaar_data_auto_") && f.name.endsWith(".json")
        } ?: return
        if (autoFiles.size <= MAX_AUTO_BACKUPS) return
        autoFiles.sortedBy { it.name }.dropLast(MAX_AUTO_BACKUPS).forEach { it.delete() }
    }
}
