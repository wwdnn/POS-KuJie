package org.json

class JSONObject internal constructor(private val fields: Map<String, Any?>) {
    constructor(text: String) : this(JsonFixture(text).read() as Map<String, Any?>)

    fun getJSONObject(key: String): JSONObject = JSONObject(fields.getValue(key) as Map<String, Any?>)
    fun optJSONObject(key: String): JSONObject? = (fields[key] as? Map<String, Any?>)?.let(::JSONObject)
    fun getJSONArray(key: String): JSONArray = JSONArray(fields.getValue(key) as List<Any?>)
    fun optJSONArray(key: String): JSONArray? = (fields[key] as? List<Any?>)?.let(::JSONArray)
    fun getString(key: String): String = fields.getValue(key) as String
    fun optString(key: String): String = fields[key] as? String ?: ""
    fun getInt(key: String): Int = (fields.getValue(key) as Number).toInt()
    fun optInt(key: String): Int = (fields[key] as? Number)?.toInt() ?: 0
    fun getLong(key: String): Long = (fields.getValue(key) as Number).toLong()
    fun optLong(key: String): Long = (fields[key] as? Number)?.toLong() ?: 0
    fun isNull(key: String): Boolean = fields[key] == null
}

class JSONArray internal constructor(private val values: List<Any?>) {
    fun length(): Int = values.size
    fun getJSONObject(index: Int): JSONObject = JSONObject(values[index] as Map<String, Any?>)
}

private class JsonFixture(private val text: String) {
    private var index = 0

    fun read(): Any? {
        whitespace()
        return when (text[index]) {
            '{' -> objectValue()
            '[' -> arrayValue()
            '"' -> stringValue()
            'n' -> { index += 4; null }
            else -> numberValue()
        }
    }

    private fun objectValue(): Map<String, Any?> {
        index++
        val result = mutableMapOf<String, Any?>()
        whitespace()
        while (text[index] != '}') {
            val key = stringValue()
            whitespace()
            index++
            result[key] = read()
            whitespace()
            if (text[index] == ',') { index++; whitespace() } else break
        }
        index++
        return result
    }

    private fun arrayValue(): List<Any?> {
        index++
        val result = mutableListOf<Any?>()
        whitespace()
        while (text[index] != ']') {
            result.add(read())
            whitespace()
            if (text[index] == ',') { index++; whitespace() } else break
        }
        index++
        return result
    }

    private fun stringValue(): String {
        index++
        val result = StringBuilder()
        while (text[index] != '"') {
            if (text[index] == '\\') index++
            result.append(text[index++])
        }
        index++
        return result.toString()
    }

    private fun numberValue(): Long {
        val start = index
        while (index < text.length && (text[index].isDigit() || text[index] == '-')) index++
        return text.substring(start, index).toLong()
    }

    private fun whitespace() {
        while (index < text.length && text[index].isWhitespace()) index++
    }
}
