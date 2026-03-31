$(function(){
  $('.ui.modal').modal();

  var clipboard = new Clipboard('.copyable');

  var $customShortId = $('#customShortid');
  var $shortId = $('#shortid');
  var $customTheme = 'check';
  var $placeholder_old = '请等待分配临时邮箱';
  var $placeholder_new = '请输入不带后缀邮箱账号';
  var $maillist = $('#maillist');

  // --- WebSocket connection ---
  var ws = null;
  var reconnectTimer = null;

  function wsUrl() {
    var protocol = location.protocol === 'https:' ? 'wss:' : 'ws:';
    return protocol + '//' + location.host + '/ws';
  }

  function connect() {
    if (ws) {
      try { ws.close(); } catch(e) {}
    }
    ws = new WebSocket(wsUrl());

    ws.onopen = function() {
      var shortid = localStorage.getItem('shortid');
      if (!shortid) {
        wsSend({type: 'request_shortid'});
      } else {
        wsSend({type: 'set_shortid', id: shortid});
      }
    };

    ws.onmessage = function(event) {
      var msg = JSON.parse(event.data);
      switch(msg.type) {
        case 'shortid':
          setMailAddress(msg.id);
          break;
        case 'mail':
          onMailReceived(msg.data);
          break;
      }
    };

    ws.onclose = function() {
      // Auto-reconnect after 3 seconds
      if (!reconnectTimer) {
        reconnectTimer = setTimeout(function() {
          reconnectTimer = null;
          connect();
        }, 3000);
      }
    };

    ws.onerror = function() {
      ws.close();
    };
  }

  function wsSend(obj) {
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify(obj));
    }
  }

  // --- Mail address management ---
  function setMailAddress(id) {
    localStorage.setItem('shortid', id);
    var mailaddress = id + '@' + location.hostname;
    $('#shortid').val(mailaddress)
      .parent().siblings('button').find('.mail')
      .attr('data-clipboard-text', mailaddress);
  }

  // --- Custom short ID ---
  $customShortId.on('click', function() {
    var self = $(this);
    if (self.hasClass('edit')) {
      $shortId.prop('disabled', false);
      $shortId.val('');
      self.removeClass('edit');
      self.toggleClass($customTheme);
      $shortId.prop('placeholder', $placeholder_new);
    } else {
      $shortId.prop('disabled', true);
      self.removeClass('check');
      self.toggleClass('edit');
      $shortId.prop('placeholder', $placeholder_old);
      var mailUser = $shortId.val();
      if (mailUser) {
        wsSend({type: 'set_shortid', id: mailUser});
      }
    }
  });

  // --- Refresh short ID ---
  $('#refreshShortid').click(function() {
    wsSend({type: 'request_shortid'});
  });

  // --- Mail list click ---
  $maillist.on('click', 'tr', function() {
    var mail = $(this).data('mail');
    $('#mailcard .header').text(mail.headers.subject || '无主题');
    if (mail.html) {
      $('#mailcard .content:last').html(mail.html);
    } else {
      $('#mailcard .content:last').text(mail.text || '');
    }
    $('#mailcard i').off('click').on('click', function() {
      $('#raw').modal('show');
    });
    $('#raw .header').text('RAW');
    $('#raw .content').html(
      $('<pre>').html(
        $('<code>').addClass('language-json').text(JSON.stringify(mail, null, 2))
      )
    );
    if (window.Prism) Prism.highlightAll();
  });

  // --- Mail notification ---
  function onMailReceived(mail) {
    // Browser notification
    if ('Notification' in window) {
      if (Notification.permission === 'granted') {
        new Notification('New mail from ' + mail.headers.from);
      } else if (Notification.permission !== 'denied') {
        Notification.requestPermission(function(permission) {
          if (permission === 'granted') {
            new Notification('New mail from ' + mail.headers.from);
          }
        });
      }
    }

    // Add to mail list
    var $tr = $('<tr>').data('mail', mail);
    $tr
      .append($('<td>').text(mail.headers.from))
      .append($('<td>').text(mail.headers.subject || '无主题'))
      .append($('<td>').text(mail.headers.date ? new Date(mail.headers.date).toLocaleTimeString() : ''));
    $maillist.prepend($tr);
  }

  // Start connection
  connect();
});
