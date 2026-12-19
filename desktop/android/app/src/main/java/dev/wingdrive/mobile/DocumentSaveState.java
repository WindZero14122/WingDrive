package dev.wingdrive.mobile;

/** Activity-thread state; hold the operation through the copy, not only the picker. */
final class DocumentSaveState<T> {
    private T pending;
    private int request;
    private boolean copying;
    private volatile boolean closed;

    boolean closed() { return closed; }
    boolean busy() { return pending != null; }

    void begin(int code, T operation) {
        if (closed || busy()) throw new IllegalStateException();
        request = code;
        pending = operation;
    }

    T acceptPicker(int code) {
        if (pending == null || code != request || copying) return null;
        copying = true;
        return pending;
    }

    T finish(int code) {
        if (code != request || pending == null) return null;
        T result = pending;
        pending = null;
        copying = false;
        return result;
    }

    T close() {
        closed = true;
        return finish(request);
    }
}
