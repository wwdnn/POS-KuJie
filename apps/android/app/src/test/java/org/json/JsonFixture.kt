package org.json

class JSONObject internal constructor(private val fields: MutableMap<String, Any?>) {
    constructor(text: String) : this(LinkedHashMap(JsonFixture(text).read() as Map<String, Any?>))
    constructor() : this(LinkedHashMap())
    fun put(key: String, value: Long): JSONObject = put(key, value as Any?)
    fun put(key: String, value: Int): JSONObject = put(key, value as Any?)
    fun put(key: String, value: Boolean): JSONObject = put(key, value as Any?)
    fun put(key: String, value: Any?): JSONObject { fields[key] = value; return this }

    fun getJSONObject(key: String): JSONObject = JSONObject(LinkedHashMap(fields.getValue(key) as Map<String, Any?>))
    fun optJSONObject(key: String): JSONObject? = (fields[key] as? Map<String, Any?>)?.let { JSONObject(LinkedHashMap(it)) }
    fun getJSONArray(key: String): JSONArray = fields.getValue(key) as? JSONArray ?: JSONArray(ArrayList(fields.getValue(key) as List<*>))
    fun optJSONArray(key: String): JSONArray? = (fields[key] as? List<Any?>)?.let { JSONArray(ArrayList(it)) }
    fun getString(key: String): String = fields.getValue(key) as String
    fun optString(key: String): String = fields[key] as? String ?: ""
    fun optString(key: String, fallback: String): String = fields[key] as? String ?: fallback
    fun getInt(key: String): Int = (fields.getValue(key) as Number).toInt()
    fun optInt(key: String): Int = (fields[key] as? Number)?.toInt() ?: 0
    fun getLong(key: String): Long = (fields.getValue(key) as Number).toLong()
    fun optLong(key: String): Long = (fields[key] as? Number)?.toLong() ?: 0
    fun isNull(key: String): Boolean = fields[key] == null
    fun optBoolean(key: String, fallback: Boolean): Boolean = fields[key] as? Boolean ?: fallback
    fun getBoolean(key: String): Boolean = fields.getValue(key) as Boolean
    fun has(key: String): Boolean = fields.containsKey(key)
}

class JSONArray internal constructor(private val values: MutableList<Any?>) {
    constructor() : this(ArrayList())
    constructor(text: String) : this(ArrayList(JsonFixture(text).read() as List<Any?>))
    fun put(value: Any?): JSONArray { values.add(value); return this }
    fun length(): Int = values.size
    fun getJSONObject(index: Int): JSONObject = values[index] as? JSONObject ?: JSONObject(LinkedHashMap(values[index] as Map<String, Any?>))
    fun getString(index: Int): String = values[index] as String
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
            't' -> { index += 4; true }
            'f' -> { index += 5; false }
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
            if (text[index] == '\\') { index++; result.append(if (text[index] == 'n') '\n'.also { index++ } else text[index++]); continue }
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
